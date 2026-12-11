/*
Package notify sends desktop notifications over D-Bus (spec 001 D5).

The original ran notify-send; this is the same call, org.freedesktop
.Notifications.Notify on the session bus, without the subprocess. The hints
are the ones the original passed, so the notification sounds and looks the
same on the same desktop.
*/
package notify

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

// AppName is what the desktop shows as the sender.
const AppName = "ototo"

// Icons and sounds the original used.
const (
	IconAudio   = "audio-card"
	IconFailure = "dialog-error"
	IconWarning = "dialog-warning"
	SoundNew    = "message-new-instant"
)

// What a notification is about, so a front end can route one kind
// somewhere other than the desktop's notification service.
const (
	KindSwitched   = "switched"   // the output changed
	KindConnecting = "connecting" // a Bluetooth connect is under way
	KindFailure    = "failure"    // something did not happen
	KindCall       = "call"       // an app joined a call; its levels (spec 008)
)

// Notification is one message.
type Notification struct {
	// Kind is one of the Kind constants; empty is a plain message.
	Kind  string
	Title string
	Body  string
	// Icon is a theme icon name; empty means IconAudio.
	Icon string
	// Sound is a theme sound name; empty means SoundNew.
	Sound string
	// Replaces is the id of an earlier notification to update in place, 0
	// for a new one.
	Replaces uint32
	// Timeout in milliseconds. Zero here means the desktop's default; a
	// notification that must stay until dismissed asks for Sticky. On the
	// wire, 0 is "never expire" and -1 is the default, which is why this
	// field is not passed through as it is.
	Timeout int32
	// Sticky keeps the notification until the person dismisses it.
	Sticky bool
	// Hotkey says the message is about an operation a key press started
	// (spec 003 R2.1), so a front end can route it where the person who
	// pressed the key is looking. The bus ignores it.
	Hotkey bool
	// Warn says the message reports something wrong without being a
	// failure: a muted or low level (spec 008 R3.3). The indicator draws it
	// as a warning; the bus ignores it.
	Warn bool
}

// expiry is the wire value: -1 for the desktop's default, 0 for never.
func (n Notification) expiry() int32 {
	switch {
	case n.Sticky:
		return 0
	case n.Timeout > 0:
		return n.Timeout
	default:
		return -1
	}
}

// Notifier sends notifications. Send returns the id the desktop assigned.
type Notifier interface {
	Send(n Notification) (uint32, error)
}

// Bus is a Notifier over the session bus.
type Bus struct {
	conn *dbus.Conn
}

// Session connects to the session bus. The connection is shared with the
// rest of the process by godbus, so this is cheap to call more than once.
func Session() (*Bus, error) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to the session bus: %w", err)
	}
	return &Bus{conn: conn}, nil
}

// Send delivers one notification.
func (b *Bus) Send(n Notification) (uint32, error) {
	if n.Icon == "" {
		n.Icon = IconAudio
	}
	if n.Sound == "" {
		n.Sound = SoundNew
	}
	hints := map[string]dbus.Variant{
		"sound-name": dbus.MakeVariant(n.Sound),
	}
	obj := b.conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	var id uint32
	err := obj.Call("org.freedesktop.Notifications.Notify", 0,
		AppName, n.Replaces, n.Icon, n.Title, n.Body, []string{}, hints, n.expiry()).Store(&id)
	if err != nil {
		return 0, fmt.Errorf("send the notification: %w", err)
	}
	return id, nil
}

// Discard is a Notifier that drops everything: for a machine with no
// notification service, and for tests.
type Discard struct{}

// Send drops the notification.
func (Discard) Send(Notification) (uint32, error) { return 0, nil }

// Recorder keeps what was sent, for tests.
type Recorder struct {
	Sent []Notification
}

// Send records the notification.
func (r *Recorder) Send(n Notification) (uint32, error) {
	r.Sent = append(r.Sent, n)
	return uint32(len(r.Sent)), nil //nolint:gosec // a test counter
}
