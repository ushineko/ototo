package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ushineko/ototo/internal/audio"
	"github.com/ushineko/ototo/internal/config"
	"github.com/ushineko/ototo/internal/notify"
)

const teams = "Teams for Linux"

func mic(app string, pid int) audio.SourceOutput {
	return audio.SourceOutput{App: app, PID: pid, Source: 1, VolumePercent: 100}
}

func play(app string, percent int, mute bool) audio.SinkInput {
	return audio.SinkInput{App: app, Sink: 1, VolumePercent: percent, Mute: mute}
}

func capturing(so ...audio.SourceOutput) CallSnapshot {
	return CallSnapshot{Capture: so, OwnPID: 4242}
}

// TestACallIsAnnouncedOncePerCall: the first capture stream starts the call;
// a second one from the same app, or a reopen on a device change, does not
// start another; after callGrace with no capture stream, the next one does
// (spec 008 D5).
func TestACallIsAnnouncedOncePerCall(t *testing.T) {
	var tr CallTracker
	t0 := time.Unix(1_000_000, 0)

	require.Equal(t, []string{teams}, tr.Joined(capturing(mic(teams, 1)), t0))
	require.Empty(t, tr.Joined(capturing(mic(teams, 1), mic(teams, 1)), t0.Add(time.Second)),
		"a second capture stream in the same call was announced")

	// The mic closes and reopens inside the grace: the same call.
	require.Empty(t, tr.Joined(capturing(), t0.Add(2*time.Second)))
	require.Empty(t, tr.Joined(capturing(mic(teams, 1)), t0.Add(2*time.Second+callGrace-time.Millisecond)),
		"a reopen inside the grace was announced as a new call")

	// The call ends; the next one, past the grace, is announced.
	require.Empty(t, tr.Joined(capturing(), t0.Add(20*time.Second)))
	require.Equal(t, []string{teams}, tr.Joined(capturing(mic(teams, 1)), t0.Add(20*time.Second+callGrace)))
}

// TestTwoAppsAreTwoCalls: each app has its own call.
func TestTwoAppsAreTwoCalls(t *testing.T) {
	var tr CallTracker
	now := time.Unix(1_000_000, 0)
	require.Equal(t, []string{"Slack", teams}, tr.Joined(capturing(mic(teams, 1), mic("Slack", 2)), now))
}

// TestWhatIsNotACall: a recorder on a sink's monitor, ototo's own capture and
// plumbing with no application name never start a call (spec 008 R2.2).
func TestWhatIsNotACall(t *testing.T) {
	var tr CallTracker
	now := time.Unix(1_000_000, 0)
	monitor := mic("OBS", 7)
	monitor.Monitor = true
	require.Empty(t, tr.Joined(capturing(monitor, mic("ototo", 4242), mic("", 9)), now))
}

// TestTheLevelsSay: what the line says for each state of the streams
// (spec 008 R2.3, R3.1, D6, D7).
func TestTheLevelsSay(t *testing.T) {
	mutedSink := []audio.Device{{Index: 1, Mute: true}}
	mutedSource := []audio.Device{{Index: 1, Mute: true}}
	cases := []struct {
		name string
		sn   CallSnapshot
		want string
		bad  bool
	}{
		{"normal", CallSnapshot{Playback: []audio.SinkInput{play(teams, 100, false)}, Capture: []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback 100%, mic 100%", false},
		{"every stream muted", CallSnapshot{
			Playback: []audio.SinkInput{play(teams, 100, true), play(teams, 100, true)},
			Capture:  []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback MUTED (stream), mic 100%", true},
		{"some streams muted", CallSnapshot{
			Playback: []audio.SinkInput{play(teams, 100, true), play(teams, 100, false), play(teams, 100, true)},
			Capture:  []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback MUTED (stream, 2 of 3 streams), mic 100%", true},
		{"low mic", CallSnapshot{Playback: []audio.SinkInput{play(teams, 100, false)},
			Capture: []audio.SourceOutput{{App: teams, PID: 1, Source: 1, VolumePercent: 20}}},
			"Teams for Linux joined a call: playback 100%, mic 20% LOW", true},
		{"muted outranks low", CallSnapshot{
			Playback: []audio.SinkInput{play(teams, 10, false), play(teams, 100, true)},
			Capture:  []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback MUTED (stream, 1 of 2 streams), mic 100%", true},
		{"device muted, stream at 100%", CallSnapshot{Playback: []audio.SinkInput{play(teams, 100, false)},
			Capture: []audio.SourceOutput{mic(teams, 1)}, Sinks: mutedSink},
			"Teams for Linux joined a call: playback MUTED (device), mic 100%", true},
		{"mic source muted", CallSnapshot{Playback: []audio.SinkInput{play(teams, 100, false)},
			Capture: []audio.SourceOutput{mic(teams, 1)}, Sources: mutedSource},
			"Teams for Linux joined a call: playback 100%, mic MUTED (device)", true},
		{"no playback stream yet", CallSnapshot{Capture: []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback no stream, mic 100%", false},
		{"another app's streams do not count", CallSnapshot{
			Playback: []audio.SinkInput{play("Firefox", 100, true), play(teams, 80, false)},
			Capture:  []audio.SourceOutput{mic(teams, 1)}},
			"Teams for Linux joined a call: playback 80%, mic 100%", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := Levels(teams, c.sn, config.DefaultCallLowPercent)
			require.Equal(t, c.want, l.Text())
			require.Equal(t, c.bad, l.Bad())
		})
	}
}

// fakeCalls is a sound server with streams on it. Only what a call check
// reads is implemented; the rest of server panics if reached.
type fakeCalls struct {
	server
	sn CallSnapshot
}

func (f *fakeCalls) SinkInputs() ([]audio.SinkInput, error)       { return f.sn.Playback, nil }
func (f *fakeCalls) SourceOutputs() ([]audio.SourceOutput, error) { return f.sn.Capture, nil }
func (f *fakeCalls) Sinks() ([]audio.Device, error)               { return f.sn.Sinks, nil }
func (f *fakeCalls) AllSources() ([]audio.Device, error)          { return f.sn.Sources, nil }
func (f *fakeCalls) Close() error                                 { return nil }

func callSwitcher(t *testing.T, srv *fakeCalls) (*Switcher, *notify.Recorder, Request) {
	t.Helper()
	rec := &notify.Recorder{}
	sw := &Switcher{Notifier: rec, dial: func(string) (server, error) { return srv, nil }}
	return sw, rec, Request{ConfigPath: filepath.Join(t.TempDir(), "config.json")}
}

// TestACallIsOneNotification: with the defaults, a call is one KindCall
// notification with the warning set when a level is muted, and the second
// check in the same call sends nothing (spec 008 R3.2).
func TestACallIsOneNotification(t *testing.T) {
	srv := &fakeCalls{sn: CallSnapshot{Playback: []audio.SinkInput{play(teams, 100, true)}, Capture: []audio.SourceOutput{mic(teams, 1)}}}
	sw, rec, req := callSwitcher(t, srv)

	res, err := sw.CheckCalls(context.Background(), CallCheckRequest{Request: req})
	require.NoError(t, err)
	require.Len(t, res.Joined, 1)
	require.Len(t, rec.Sent, 1)
	n := rec.Sent[0]
	require.Equal(t, notify.KindCall, n.Kind)
	require.Equal(t, "Teams for Linux joined a call", n.Title)
	require.Equal(t, "Teams for Linux joined a call: playback MUTED (stream), mic 100%", n.Body)
	require.True(t, n.Warn)
	require.Equal(t, notify.IconWarning, n.Icon)

	_, err = sw.CheckCalls(context.Background(), CallCheckRequest{Request: req})
	require.NoError(t, err)
	require.Len(t, rec.Sent, 1, "the same call was announced twice")
}

// TestSayNothingSendsNothing: with both settings off the call is still
// tracked, and nothing is sent.
func TestSayNothingSendsNothing(t *testing.T) {
	srv := &fakeCalls{sn: CallSnapshot{Capture: []audio.SourceOutput{mic(teams, 1)}}}
	sw, rec, req := callSwitcher(t, srv)
	cfg := config.Default()
	cfg.CallLevelsNotify, cfg.CallLevelsInOSD = false, false
	require.NoError(t, config.Save(req.ConfigPath, cfg))

	res, err := sw.CheckCalls(context.Background(), CallCheckRequest{Request: req})
	require.NoError(t, err)
	require.Len(t, res.Joined, 1)
	require.Empty(t, rec.Sent)
}

// TestTheLowThresholdIsTheSetting: call_low_percent moves where LOW starts.
func TestTheLowThresholdIsTheSetting(t *testing.T) {
	srv := &fakeCalls{sn: CallSnapshot{Playback: []audio.SinkInput{play(teams, 50, false)}, Capture: []audio.SourceOutput{mic(teams, 1)}}}
	sw, rec, req := callSwitcher(t, srv)
	cfg := config.Default()
	cfg.CallLowPercent = 60
	require.NoError(t, config.Save(req.ConfigPath, cfg))

	_, err := sw.CheckCalls(context.Background(), CallCheckRequest{Request: req})
	require.NoError(t, err)
	require.Len(t, rec.Sent, 1)
	require.Equal(t, "Teams for Linux joined a call: playback 50% LOW, mic 100%", rec.Sent[0].Body)
}

// TestTheCallSettingsAreWritten: SetSwitches writes both call keys (R4.3).
func TestTheCallSettingsAreWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	off, on := false, true
	cfg, err := SetSwitches(context.Background(), SetSwitchesRequest{Request: Request{ConfigPath: path},
		CallLevelsNotify: &off, CallLevelsInOSD: &on})
	require.NoError(t, err)
	require.False(t, cfg.CallLevelsNotify)
	require.True(t, cfg.CallLevelsInOSD)
	back, _, err := config.Load(path)
	require.NoError(t, err)
	require.False(t, back.CallLevelsNotify)
	require.True(t, back.CallLevelsInOSD)
}
