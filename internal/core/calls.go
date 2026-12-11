package core

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ushineko/ototo/internal/audio"
	"github.com/ushineko/ototo/internal/config"
	"github.com/ushineko/ototo/internal/notify"
)

/*
An app joining a call (spec 008).

WirePlumber saves each app's own volume and mute under its application.name
and puts them back on every stream the app opens, so a mute set by one stray
click returns on every later call, and nothing on the screen says so. When an
app starts recording from a microphone, which is what joining a call looks
like to the sound server, ototo says what that app's playback and mic levels
are.
*/

// callGrace is how long an app must have had no capture stream before its
// next one is a new call (D5): an app that reopens its microphone on a
// device change is still in the same call.
const callGrace = 10 * time.Second

// CallSnapshot is what a call check reads from the sound server.
type CallSnapshot struct {
	Playback []audio.SinkInput
	Capture  []audio.SourceOutput
	Sinks    []audio.Device
	// Sources are all of them, monitors included.
	Sources []audio.Device
	// OwnPID is this process: its own streams are never a call.
	OwnPID int
}

// isCall says whether a capture stream is an app on a microphone (D1, R2.2).
func (sn CallSnapshot) isCall(so audio.SourceOutput) bool {
	if so.App == "" || so.Monitor {
		return false
	}
	return sn.OwnPID == 0 || so.PID != sn.OwnPID
}

/*
CallTracker remembers which apps are in a call, so each call is announced
once (R2.1). The zero value is ready. It is not safe for concurrent use; the
Switcher guards its own.
*/
type CallTracker struct {
	inCall map[string]bool
	// goneAt is when an app was first seen without a capture stream.
	goneAt map[string]time.Time
}

// Joined returns, sorted, the apps whose call starts with this snapshot.
func (t *CallTracker) Joined(sn CallSnapshot, now time.Time) []string {
	if t.inCall == nil {
		t.inCall, t.goneAt = map[string]bool{}, map[string]time.Time{}
	}
	calling := map[string]bool{}
	for _, so := range sn.Capture {
		if sn.isCall(so) {
			calling[so.App] = true
		}
	}
	var joined []string
	for app := range calling {
		if t.inCall[app] {
			continue
		}
		gone, seen := t.goneAt[app]
		if !seen || now.Sub(gone) >= callGrace {
			joined = append(joined, app)
		}
		t.inCall[app] = true
		delete(t.goneAt, app)
	}
	for app := range t.inCall {
		if !calling[app] {
			delete(t.inCall, app)
			t.goneAt[app] = now
		}
	}
	sort.Strings(joined)
	return joined
}

// SideLevel is one direction of an app's audio: its playback or its mic.
type SideLevel struct {
	// Streams is how many the app has on this side; Affected is how many of
	// them are in the reported state, when that state is muted or low.
	Streams  int
	Affected int
	// Percent is the reported stream's own level.
	Percent int
	// StreamMuted and DeviceMuted say where a mute is (D7).
	StreamMuted bool
	DeviceMuted bool
	Low         bool
}

// Muted says the side is silent.
func (s SideLevel) Muted() bool { return s.StreamMuted || s.DeviceMuted }

// Bad says the side is muted or low.
func (s SideLevel) Bad() bool { return s.Muted() || s.Low }

// CallLevels is an app's playback and mic as the call starts.
type CallLevels struct {
	App      string
	Playback SideLevel
	Mic      SideLevel
}

// Bad says either side is muted or low.
func (l CallLevels) Bad() bool { return l.Playback.Bad() || l.Mic.Bad() }

// Title is the notification's title.
func (l CallLevels) Title() string { return l.App + " joined a call" }

// Text is the one line both the notification and the indicator say (R3.1).
func (l CallLevels) Text() string {
	return fmt.Sprintf("%s: playback %s, mic %s", l.Title(), l.Playback.text(), l.Mic.text())
}

func (s SideLevel) text() string {
	if s.Streams == 0 {
		return "no stream"
	}
	var b strings.Builder
	var where []string
	switch {
	case s.Muted():
		b.WriteString("MUTED")
		if s.StreamMuted {
			where = append(where, "stream")
		}
		if s.DeviceMuted {
			where = append(where, "device")
		}
	case s.Low:
		fmt.Fprintf(&b, "%d%% LOW", s.Percent)
	default:
		fmt.Fprintf(&b, "%d%%", s.Percent)
		return b.String()
	}
	what := strings.Join(where, " and ")
	if s.Affected < s.Streams {
		if what != "" {
			what += ", "
		}
		what += fmt.Sprintf("%d of %d streams", s.Affected, s.Streams)
	}
	if what != "" {
		b.WriteString(" (" + what + ")")
	}
	return b.String()
}

// stream is one stream reduced to what the worst-of comparison needs.
type stream struct {
	percent             int
	streamMute, devMute bool
}

// rank orders states, worst first: muted, low, normal (D6).
func (s stream) rank(low int) int {
	switch {
	case s.streamMute || s.devMute:
		return 0
	case s.percent < low:
		return 1
	default:
		return 2
	}
}

// worst is the side as its worst stream, with how many share that state.
func worst(streams []stream, low int) SideLevel {
	side := SideLevel{Streams: len(streams)}
	if len(streams) == 0 {
		return side
	}
	w := streams[0]
	for _, s := range streams[1:] {
		if s.rank(low) < w.rank(low) || (s.rank(low) == w.rank(low) && s.percent < w.percent) {
			w = s
		}
	}
	r := w.rank(low)
	if r < 2 {
		for _, s := range streams {
			if s.rank(low) == r {
				side.Affected++
			}
		}
	}
	side.Percent = w.percent
	side.Low = r == 1
	if r == 0 {
		// Every muted stream counts, and the mute is named where any of
		// them has it.
		for _, s := range streams {
			side.StreamMuted = side.StreamMuted || s.streamMute
			side.DeviceMuted = side.DeviceMuted || s.devMute
		}
	}
	return side
}

// Levels is the app's playback and mic in sn (R2.3). low is the percentage
// under which a level is LOW.
func Levels(app string, sn CallSnapshot, low int) CallLevels {
	sinkMuted := map[uint32]bool{}
	for _, d := range sn.Sinks {
		sinkMuted[d.Index] = d.Mute
	}
	sourceMuted := map[uint32]bool{}
	for _, d := range sn.Sources {
		sourceMuted[d.Index] = d.Mute
	}
	var play, mic []stream
	for _, si := range sn.Playback {
		if si.App == app {
			play = append(play, stream{percent: si.VolumePercent, streamMute: si.Mute, devMute: sinkMuted[si.Sink]})
		}
	}
	for _, so := range sn.Capture {
		if so.App == app && sn.isCall(so) {
			mic = append(mic, stream{percent: so.VolumePercent, streamMute: so.Mute, devMute: sourceMuted[so.Source]})
		}
	}
	return CallLevels{App: app, Playback: worst(play, low), Mic: worst(mic, low)}
}

// callServer is what a call check reads. *audio.Client is one; the demo
// server and the switching tests' fakes are not, and a check over them
// finds no calls.
type callServer interface {
	SinkInputs() ([]audio.SinkInput, error)
	SourceOutputs() ([]audio.SourceOutput, error)
	Sinks() ([]audio.Device, error)
	AllSources() ([]audio.Device, error)
}

// CallCheckRequest asks whether an app has just joined a call.
type CallCheckRequest struct {
	Request
}

// CallCheckResult is every app whose call started, with its levels.
type CallCheckResult struct {
	Joined []CallLevels
}

/*
CheckCalls reads the streams, finds the apps that have just joined a call,
and announces each one through the notifier as a KindCall message (R3), when
the settings ask for it anywhere. The tracker is the Switcher's, so the
resident process announces each call once. A read that fails announces
nothing (R5.2).
*/
func (s *Switcher) CheckCalls(_ context.Context, req CallCheckRequest) (CallCheckResult, error) {
	var res CallCheckResult
	cfg, _, err := config.Load(req.ConfigPath)
	if err != nil {
		return res, err
	}
	srv, err := s.connect(req.Server)
	if err != nil {
		return res, err
	}
	defer func() { _ = srv.Close() }()
	cs, ok := srv.(callServer)
	if !ok {
		return res, nil
	}
	sn, err := readCallSnapshot(cs)
	if err != nil {
		return res, err
	}

	s.mu.Lock()
	joined := s.calls.Joined(sn, time.Now())
	s.mu.Unlock()

	for _, app := range joined {
		l := Levels(app, sn, cfg.CallLow())
		res.Joined = append(res.Joined, l)
		req.Events.logf(LevelDebug, "call: %s joined; %s", app, l.Text())
		if !cfg.CallLevelsNotify && !cfg.CallLevelsInOSD {
			continue
		}
		n := notify.Notification{Kind: notify.KindCall, Title: l.Title(), Body: l.Text(), Warn: l.Bad()}
		if l.Bad() {
			n.Icon = notify.IconWarning
		}
		if _, err := s.notifier().Send(n); err != nil {
			req.Events.logf(LevelWarn, "call notification: %v", err)
		}
	}
	return res, nil
}

func readCallSnapshot(cs callServer) (CallSnapshot, error) {
	sn := CallSnapshot{OwnPID: os.Getpid()}
	var err error
	if sn.Capture, err = cs.SourceOutputs(); err != nil {
		return sn, err
	}
	if sn.Playback, err = cs.SinkInputs(); err != nil {
		return sn, err
	}
	if sn.Sinks, err = cs.Sinks(); err != nil {
		return sn, err
	}
	if sn.Sources, err = cs.AllSources(); err != nil {
		return sn, err
	}
	return sn, nil
}
