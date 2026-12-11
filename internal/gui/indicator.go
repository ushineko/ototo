package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	fd "github.com/ushineko/fynedesygn"
	"github.com/ushineko/fynedesygn/glance"
	fdtheme "github.com/ushineko/fynedesygn/theme"
	"github.com/ushineko/fynedesygn/widgets"

	"github.com/ushineko/ototo/internal/config"

	"github.com/ushineko/ototo/internal/audio"
	"github.com/ushineko/ototo/internal/core"
	"github.com/ushineko/ototo/internal/desktop"
	"github.com/ushineko/ototo/internal/devices"
	"github.com/ushineko/ototo/internal/notify"
)

// The indicator's timing. How long it stays is the osd_hold_ms setting
// (spec 003 R4), read at every show, with a switch or a message held
// config.OSDHoldExtraMS longer: both are worth a longer look than a step of
// the volume. A server event is read 80 ms after it arrives so a burst of
// changes is one read. The bridge is re-wired 150 ms after the last sink or
// card event, when a profile switch has finished recreating its nodes.
const (
	indicatorDebounce = 80 * time.Millisecond
	bridgeDebounce    = 150 * time.Millisecond
	// callSettle is how long after a capture stream appears or goes the
	// streams are read for a call (spec 008 R5.1): long enough for the
	// app's playback streams to exist when its levels are read.
	callSettle     = 1500 * time.Millisecond
	indicatorWidth = 380
)

/*
indicator is the volume indicator (R8): a glance window with one meter,
shown for a moment when the volume changes and hidden on its own.

It draws a snapshot: percent and muted. Who calls it is the hotkey path,
which knows the value it just set, and the watcher, which reads the value
after the server reports a change. Both go through show, which compares the
snapshot with the last one shown, so a sink change that did not change the
volume shows nothing, and the program's own write shows once.
*/
type indicator struct {
	win   *glance.Window
	card  *glance.Card
	meter *glance.Meter
	// value is the number, drawn large: the indicator is read from across
	// the room, and the meter's own caption is sized for a panel that is
	// read up close. Its size is the osd_text_size setting.
	value    *canvas.Text
	textSize float32
	// font is the family the value and the device draw in; "" is the
	// window's own. A family is read from its file and named to the text
	// directly, which is the one path Fyne resolves before any theme.
	// family, when set, is used instead of loading font: the preview draws
	// a family the chooser has already read.
	font   string
	family *fdtheme.Font
	// icon says at a glance what the panel is: a speaker for the volume,
	// an arrow for a switch. It is what tells this panel from a
	// notification.
	icon *canvas.Image
	tr   *glance.Transient
	// device names the output under the value, so a switch is the same
	// panel with a new name: one operation, nothing to collide with.
	device *canvas.Text
	// last is the snapshot on screen or last shown; shown says whether it
	// has been drawn at all.
	last  volumeSnapshot
	shown bool
}

type volumeSnapshot struct {
	percent int
	muted   bool
	device  string
	// note is a line of text drawn where the device name goes, over the
	// volume the panel already shows: "Connecting to X", or why a switch
	// failed (spec 003 D3). bad draws it as a warning.
	note string
	bad  bool
}

// newIndicator builds the window; it is not shown.
func newIndicator(a fyne.App) *indicator {
	w := glance.NewWindow(a, glance.Options{
		Title:     desktop.IndicatorTitle,
		MinWidth:  indicatorWidth,
		OnTop:     true,
		Secondary: true,
	})
	w.Window().SetIcon(appIcon())
	in := newIndicatorBody()
	in.win = w
	in.tr = glance.NewTransient(w, config.Default().OSDHold())
	w.Panel().Add(in.card)
	in.size()
	in.tr.OnShow = func() {
		// Placed on the pointer's screen by the compositor; without KWin the
		// window stays where the compositor put it, which is not an error.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = desktop.PlaceIndicator(ctx)
	}
	return in
}

// newIndicatorBody is the panel's content: the card with the icon, the
// value, the meter and the device name. It is what the window shows and
// what the font chooser previews, so the preview is the indicator itself.
func newIndicatorBody() *indicator {
	m := glance.NewMeter("", 0)
	value := canvas.NewText("", widgets.StatusColor(fd.StatusGood))
	value.Alignment = fyne.TextAlignCenter
	value.TextStyle = fyne.TextStyle{Bold: true}
	value.TextSize = config.DefaultOSDTextSize
	icon := canvas.NewImageFromResource(theme.VolumeUpIcon())
	icon.FillMode = canvas.ImageFillContain
	device := canvas.NewText("", theme.Color(theme.ColorNameForeground))
	device.Alignment = fyne.TextAlignCenter
	card := glance.NewCard("ototo")
	card.AddObject(container.NewBorder(nil, nil, icon, nil, container.NewVBox(value, m.Object(), device)))
	return &indicator{card: card, meter: m, value: value, icon: icon, device: device,
		textSize: config.DefaultOSDTextSize}
}

/*
indicatorPreview draws the indicator as it would look in a family at a
size, for the font chooser: the same body, a level and the playing device.
family nil is the window's font.
*/
func indicatorPreview(family *fdtheme.Font, size float32, device string) fyne.CanvasObject {
	in := newIndicatorBody()
	in.textSize = size
	in.family = family
	in.draw(volumeSnapshot{percent: 57, device: device})
	return in.card.Object()
}

// size applies the text size to the value and scales the icon with it.
func (in *indicator) size() {
	if in.textSize <= 0 {
		in.textSize = config.DefaultOSDTextSize
	}
	in.value.TextSize = in.textSize
	in.device.TextSize = max(in.textSize*0.45, 11)
	side := in.textSize * 1.6
	in.icon.SetMinSize(fyne.NewSize(side, side))
	family := in.family
	if family == nil {
		family = fdtheme.LoadFont(in.font) // nil for "" and for a family that will not read
	}
	in.value.FontSource = family.Face(fyne.TextStyle{Bold: true})
	in.device.FontSource = family.Face(fyne.TextStyle{})
}

// draw sets the meter from a snapshot. The caption is padded to a fixed
// width so the panel does not change size between 5% and 100%.
func (in *indicator) draw(v volumeSnapshot) {
	fraction := float64(v.percent) / audio.MaxVolumePercent
	caption := glance.Pad(fmt.Sprintf("%d", v.percent), 3, "%", 1)
	st := fd.StatusGood
	icon := theme.VolumeUpIcon()
	switch {
	case v.muted:
		caption = "muted"
		st = fd.StatusInfo
		icon = theme.VolumeMuteIcon()
	case v.percent > 100:
		st = fd.StatusWarn
	case v.percent < 34:
		icon = theme.VolumeDownIcon()
	}
	// A message takes the device line and, when it is a failure, the icon
	// and the colour of that line: the panel is still the volume, and what
	// went wrong is not read as an ordinary switch.
	under, underColor := v.device, theme.Color(theme.ColorNameForeground)
	if v.note != "" {
		under = v.note
		if v.bad {
			underColor = widgets.StatusColor(fd.StatusBad)
			icon = theme.ErrorIcon()
		}
	}
	in.meter.Set(fraction, "", st)
	in.size()
	in.value.Text = caption
	in.value.Color = widgets.StatusColor(st)
	in.value.Refresh()
	in.device.Text = under
	in.device.Color = underColor
	in.device.Refresh()
	in.icon.Resource = icon
	in.icon.Refresh()
	// A card draws once its source has answered; the first snapshot is the
	// answer. Without this the window is a 6 px strip with nothing in it.
	in.card.SetAvailable(true)
}

// show draws the snapshot and shows the window when it differs from the
// last one, on the UI thread. enabled false records the state and shows
// nothing, as the original did with the indicator turned off.
func (in *indicator) show(v volumeSnapshot, enabled bool) { in.showFor(v, enabled, 0) }

// showFor is show with a hold of its own; zero is the indicator's usual.
func (in *indicator) showFor(v volumeSnapshot, enabled bool, hold time.Duration) {
	// A repeated message is not a repeat: two connects in a row are two
	// events, and the person pressed the key twice (spec 003 R3.2).
	same := in.shown && v == in.last && v.note == ""
	in.last, in.shown = v, true
	if same || !enabled {
		return
	}
	in.draw(v)
	in.tr.ShowFor(hold)
}

/*
watchVolume is the subscription (R8.3): every sink change from the server
is read, debounced, and shown when the level or the mute changed. It runs
until the context ends; the window starts it and cancels it on quit.
*/
func (u *ui) watchVolume(ctx context.Context) {
	events := make(chan audio.Event, 64)
	go audio.Watch(ctx, u.server, events, func(s string) { u.events().Log(core.LevelWarn, s) })
	var timer, rewire, calls *time.Timer
	for ev := range events {
		u.events().Log(core.LevelDebug, fmt.Sprintf("server event: %s %s %d", ev.Facility, ev.Change, ev.Index))
		if (ev.Facility == audio.FacilitySink && ev.Change == audio.ChangeNew) || ev.Facility == audio.FacilityCard {
			// A profile switch recreates the Bluetooth sink and drops the
			// bridge's links; re-wire without waiting for the tick (spec 006 R3.2).
			if rewire != nil {
				rewire.Stop()
			}
			rewire = time.AfterFunc(bridgeDebounce, func() { u.sw.MaintainBridge(ctx, u.request()) })
		}
		if ev.Facility == audio.FacilitySourceOutput || ev.Reconnected {
			if calls != nil {
				calls.Stop()
			}
			calls = time.AfterFunc(callSettle, func() { u.checkCalls(ctx) })
		}
		if ev.Facility != audio.FacilitySink && !ev.Reconnected {
			continue
		}
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(indicatorDebounce, func() { u.volumeChanged(ctx) })
	}
	if timer != nil {
		timer.Stop()
	}
	if rewire != nil {
		rewire.Stop()
	}
	if calls != nil {
		calls.Stop()
	}
}

// checkCalls announces an app that has just joined a call (spec 008); the
// Switcher sends it through routingNotifier, which puts it where the
// settings say.
func (u *ui) checkCalls(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, TickInterval)
	defer cancel()
	if _, err := u.sw.CheckCalls(ctx, core.CallCheckRequest{Request: u.request()}); err != nil {
		u.events().Log(core.LevelWarn, "call check: "+err.Error())
	}
}

// volumeChanged reads the playing sink's volume and shows the indicator.
func (u *ui) volumeChanged(ctx context.Context) { u.volumeChangedFor(ctx, u.osdHold()) }

// The holds the settings ask for: one for a step of the volume, one for a
// switch or a message. Before the first status read the defaults apply.
func (u *ui) osdHold() time.Duration {
	if !u.statusOK {
		return config.Default().OSDHold()
	}
	return u.status.Config.OSDHold()
}

func (u *ui) osdLongHold() time.Duration {
	if !u.statusOK {
		return config.Default().OSDLongHold()
	}
	return u.status.Config.OSDLongHold()
}

// volumeChangedFor is volumeChanged with a hold of its own for the show.
func (u *ui) volumeChangedFor(ctx context.Context, hold time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, TickInterval)
	defer cancel()
	res, err := u.sw.Volume(ctx, core.VolumeRequest{Request: u.request()})
	if err != nil {
		u.events().Log(core.LevelWarn, "reading the volume for the indicator: "+err.Error())
		return
	}
	u.events().Log(core.LevelDebug, fmt.Sprintf("volume read: %s %d%% muted=%v", res.Sink, res.Percent, res.Muted))
	if res.Sink == devices.JamesDSPSink {
		// The filter is floating: the device it played into just went
		// away, and there is no output to show. The switch that follows
		// shows the next one; without this the indicator named the filter
		// for a moment first.
		u.events().Log(core.LevelDebug, "indicator: JamesDSP is floating; nothing to show")
		return
	}
	u.showVolumeFor(res, hold)
}

// showVolume hops to the UI thread with a volume result.
func (u *ui) showVolume(res core.VolumeResult) { u.showVolumeFor(res, u.osdHold()) }

// showVolumeFor is showVolume with a hold of its own for the show.
func (u *ui) showVolumeFor(res core.VolumeResult, hold time.Duration) {
	fyne.Do(func() {
		if u.osd == nil {
			return
		}
		u.events().Log(core.LevelDebug, fmt.Sprintf("indicator: enabled=%v", u.osdEnabled()))
		u.showTextSize()
		u.osd.showFor(volumeSnapshot{percent: res.Percent, muted: res.Muted, device: u.deviceName(res.Sink)}, u.osdEnabled(), hold)
	})
}

/*
showNote draws a line of text in the indicator over the current volume: a
hotkey's "Connecting to X", or why its switch failed (spec 003 R3). The
volume is read first so the panel is the one a switch would show; a read
that fails leaves the last snapshot's number rather than losing the
message.
*/
func (u *ui) showNote(text string, bad bool) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), TickInterval)
		defer cancel()
		res, err := u.sw.Volume(ctx, core.VolumeRequest{Request: u.request()})
		fyne.Do(func() {
			if u.osd == nil {
				return
			}
			u.showTextSize()
			// The last snapshot is read here rather than in the goroutine:
			// everything the indicator holds is the UI thread's.
			u.osd.showFor(noteSnapshot(text, bad, res, err, u.osd.last), u.osdEnabled(), u.osdLongHold())
		})
	}()
}

// noteSnapshot is the panel a message is drawn over: the volume just read,
// or the last one shown when the read failed, so a sound server that did
// not answer costs the number and not the message (spec 003 R3.3).
func noteSnapshot(text string, bad bool, res core.VolumeResult, err error, last volumeSnapshot) volumeSnapshot {
	snap := volumeSnapshot{note: text, bad: bad, percent: last.percent, muted: last.muted}
	if err == nil {
		snap.percent, snap.muted = res.Percent, res.Muted
	}
	return snap
}

// deviceName is what the list calls a sink, else the sink's own name; the
// JamesDSP sink, which the list never has, is no output at all.
func (u *ui) deviceName(sink string) string {
	if sink == devices.JamesDSPSink {
		return "No output"
	}
	for _, d := range u.status.Devices {
		if d.Sink == sink {
			return d.Name
		}
	}
	return sink
}

// osdEnabled is the setting, from the last status read; before the first
// read the default (on) applies.
func (u *ui) osdEnabled() bool {
	if !u.statusOK {
		return true
	}
	return u.status.Config.OSDEnabled
}

/*
routingNotifier is the Switcher's notifier in the window: a switch goes to
the indicator when the setting says so, and everything else, and every
failure, goes to the desktop.
*/
type routingNotifier struct {
	u   *ui
	bus notify.Notifier
	// note is where a message bound for the indicator goes; nil is the
	// window's own, which reads the volume and draws on the UI thread.
	note func(text string, bad bool)
}

func (r routingNotifier) Send(n notify.Notification) (uint32, error) {
	// What a key press says goes where the person who pressed it is
	// looking, when they have asked for that (spec 003 R2.4). The switch at
	// the end of the same operation is not here: it follows the switch
	// choice below, whichever way this one is set.
	if n.Hotkey && r.u.hotkeyInOSD() {
		r.show(noteText(n), n.Kind == notify.KindFailure)
		return 0, nil
	}
	if n.Kind == notify.KindCall {
		// An app's levels as it joins a call go to the indicator, the
		// desktop, or both (spec 008 R4.1). The core sends only when one is
		// chosen; with no settings read yet, the default is the desktop.
		inOSD, toBus := r.u.callRoutes()
		if inOSD {
			r.show(noteText(n), n.Warn)
		}
		if !toBus || r.bus == nil {
			return 0, nil
		}
		return r.bus.Send(n)
	}
	if n.Kind == notify.KindSwitched && r.u.switchInOSD() {
		// The panel with the new device's name and volume: the same show a
		// key press gets, so nothing collides with it, held for longer. The
		// list is read again first so the name is the new device's.
		go func() {
			r.u.refreshQuietly()
			r.u.volumeChangedFor(context.Background(), r.u.osdLongHold())
		}()
		return 0, nil
	}
	if r.bus == nil {
		return 0, nil
	}
	return r.bus.Send(n)
}

// show draws a message in the indicator: the window's own, unless a test
// supplied note.
func (r routingNotifier) show(text string, bad bool) {
	if r.note != nil {
		r.note(text, bad)
		return
	}
	r.u.showNote(text, bad)
}

// noteText is the one line a notification becomes in the indicator: its
// body, which already names the device or says what went wrong, with the
// title for a message that has no body.
func noteText(n notify.Notification) string {
	if n.Body != "" {
		return strings.ReplaceAll(n.Body, "\n", " ")
	}
	return n.Title
}

// switchInOSD is the setting, from the last status read.
func (u *ui) switchInOSD() bool {
	return u.statusOK && u.status.Config.SwitchInOSD
}

// callRoutes is where a call's levels go, from the last status read; before
// the first read, the defaults.
func (u *ui) callRoutes() (inOSD, toBus bool) {
	cfg := config.Default()
	if u.statusOK {
		cfg = u.status.Config
	}
	return cfg.CallLevelsInOSD, cfg.CallLevelsNotify
}

// hotkeyInOSD is the setting, from the last status read.
func (u *ui) hotkeyInOSD() bool {
	return u.statusOK && u.status.Config.HotkeyInOSD
}

// showTextSize passes the text size and the font settings to the indicator.
func (u *ui) showTextSize() {
	if !u.statusOK || u.osd == nil {
		return
	}
	if u.status.Config.OSDTextSize > 0 {
		u.osd.textSize = float32(u.status.Config.OSDTextSize)
	}
	u.osd.font = u.status.Config.OSDFont
}
