# ototo

Keeps your audio on the output you want. `ototo` (音跳び, *oto-tobi*, sound-hop,
shortened) lives in the tray, switches to the highest-priority connected
output, follows it with the matching microphone, connects Bluetooth headsets,
reroutes JamesDSP so effects never drop out, and draws a volume indicator when
you press the keys. Native Go over the PulseAudio protocol: no `pactl`, no
Python, no Qt.

It is the port of `audio-source-switcher` from
[ag-scripts](https://github.com/ushineko/ag-scripts), a PyQt6 program that has
done this job on a KDE Plasma desktop through thirteen releases, and it
replaces it. The behaviour is that program's; the spec is
[`specs/001`](specs/001-port-audio-source-switcher.md).

**Version**: 0.1.8

[Screenshots](https://github.com/ushineko/ototo/blob/main/docs/screenshots.md)
of the three sections, over invented devices.

## Table of Contents

- [What it does](#what-it-does)
- [Requirements](#requirements)
- [Installing](#installing)
- [Using it](#using-it)
- [Where things live](#where-things-live)
- [Configuration](#configuration)
- [Project layout](#project-layout)
- [Testing](#testing)
- [Changelog](#changelog)
- [License](#license)

## What it does

- **Priority auto-switching.** Order your outputs; the highest connected one
  plays. Unplug it, or power a headset off, and the next one takes over, with
  a notification.
- **Microphone association.** When the output changes, the input follows:
  matched automatically by device, pinned by you, or left alone.
- **Bluetooth.** Headsets in the same list as wired outputs, connected and
  disconnected from the window, remembered while they are away.
- **JamesDSP routing.** With JamesDSP running, its output is rewired to the
  chosen device instead of bypassing it, so equalisation survives every switch.
  If JamesDSP dies, the switch falls back to the hardware and says so.
- **Headset.** Battery and idle timeout for a SteelSeries Arctis Nova Pro,
  through `headsetcontrol`.
- **Volume indicator.** A small frameless panel on the screen the pointer is
  on, for a second and a half, when the volume changes. One switch takes the
  volume keys over for it and gives them back; the original left that step
  to the user.
- **Call levels.** When an app joins a call (opens a microphone), its own
  playback and mic levels are shown, with `MUTED` or `LOW` when they are. The
  desktop remembers an app's level and mute from one call to the next, and its
  own control only appears while the app is playing, so a stray mute stays
  hidden otherwise. A notification, the indicator, or both.
- **Tray.** Close hides to the tray; the switching continues.
- **A sound on a switch**, if you want one: a short built-in chime, or a WAV
  file of your own, played on the device that just became the output.
- **The README, in the window.** About holds this document, with the routing
  diagram; the screenshots are a page of their own, linked above.
- **Hotkeys.** A key per device, keys that step the volume, and the volume
  keys themselves, on KDE Plasma: a section of their own, with one click
  back to the desktop's stock keys and one click back to yours. The AirPods
  are the case: they do not always auto-connect when an iOS device is
  near, and a key that connects them is how they are reached. On another
  desktop the section is a page of the commands to bind yourself.
- **The desktop, on request.** Autostart and the indicator's window rule are
  switches in Settings. Nothing is written to the desktop until you turn one
  on, and each one says how it is undone.

## How it routes audio

Applications play into the default output. Without JamesDSP, that is the
device you chose. With JamesDSP running, the default stays on its sink and
`ototo` moves the filter's output to the device you chose, so the effects
apply to everything and survive every switch.

```mermaid
flowchart LR
    subgraph apps [Applications]
        A1[Browser]
        A2[Player]
        A3[Game]
    end
    subgraph server [Sound server]
        D[jamesdsp_sink<br/>the default output]
        F[JamesDSP filter]
        H1[Headphones]
        H2[Speakers]
        H3[Headset]
    end
    A1 --> D
    A2 --> D
    A3 --> D
    D --> F
    F -. "linked by ototo" .-> H1
    F -. "or" .-> H2
    F -. "or" .-> H3
    O((ototo)) -- "sets the default,<br/>moves the links" --> D
    O -- "connects, follows<br/>with the microphone" --> H3
```

The choice comes from your order: every five seconds the highest device in
it that can play becomes the output, and a Bluetooth device is connected
first. Volume keys act on the device that is playing, behind the filter.

A Bluetooth headset is reached through a small stereo bridge that `ototo`
runs (a `pw-loopback`) rather than linked to the filter directly. JamesDSP
outputs silence into the single mono port a headset has in handsfree, during
a call ([JDSP4Linux #298](https://github.com/Audio4Linux/JDSP4Linux/issues/298)),
and WirePlumber stopped putting a stereo node in front of it in 0.5.14. The
bridge stays stereo; `ototo` links it to the headset's ports and re-links it
when a call switches the profile.

## Requirements

- **A PulseAudio server, mandatory.** PipeWire with `pipewire-pulse`, or
  PulseAudio itself. `ototo` speaks the PulseAudio native protocol to
  whichever is listening, and does nothing without one.
- A desktop that draws OpenGL windows.
- Optional at run time: `pw-link` and `pw-loopback` (from PipeWire, for
  JamesDSP routing and the Bluetooth bridge),
  `bluez` (for headsets), `headsetcontrol` (for the Arctis battery). Each is
  reported when absent, and nothing else stops working.
- To build: Go 1.26 or newer, a C toolchain, and the OpenGL and X11/Wayland
  development headers (`make build` names the packages if they are missing).

**Tested on** CachyOS with KDE Plasma 6 on Wayland, PipeWire 1.6 serving the
PulseAudio protocol, and JamesDSP. That is the one machine it was written on
and runs on. The window rule, the global shortcuts and the autostart entry are
Plasma's; on another desktop the indicator keeps its titlebar and the volume
keys stay with whatever holds them. Other desktops and distributions may work
and are untested. If you try it and it does not work for you, please file an
issue with the output of `ototo --status`.

### JamesDSP, or no effects at all

JamesDSP is not required. Without it, a switch sets the chosen device as the
default output and moves the playing streams there, and that is all.

With JamesDSP running, `ototo` recognises its sink and its output ports by
name, `jamesdsp_sink` and the `jdsp_` ports in the PipeWire graph, keeps the
default output on that sink, and rewires its output to the chosen device, so
the effects apply whatever plays. If the rewiring fails, the switch falls back
to the device itself and says so.

Another effects sink, such as EasyEffects, is not recognised. It appears in
the list as an ordinary device, and a switch to a hardware device sets that
device as the default, which bypasses it. If you use one and want it routed
the way JamesDSP is, please file an issue with its sink and port names from
`pw-link -o` and `ototo --status`.

## Installing

From a checkout:

```
./install.sh
```

puts `ototo`, its launcher entry and its icon under `~/.local`. `./uninstall.sh`
removes exactly those three files and prints where your settings are.

On Arch, `make pkg-arch` builds a package from the checkout, and the Release
page carries one built by CI.

## Using it

```
ototo                 # the window, in the tray
ototo --status        # the sound server, the default output and the devices, as text
ototo --version
```

A build that is not the release says so: `0.1.0-1a2b3c4-dev` unless HEAD is on
the version's tag with a clean tree. Packages stamp their own version and are
unaffected.

Keys of your own are the Hotkeys section; the same from the command line,
on KDE Plasma:

```
ototo --desktop bind Meta+A --connect "AirPods Pro"   # a key that connects and switches to a device
ototo --desktop bind "Meta+Num++" --vol-up             # a key that steps the volume
ototo --desktop unbind Meta+A
```

The key is spelled as System Settings spells it, and lands in the settings
file either way. A custom shortcut that held the key is released, recorded
and given back when the key is; another program's own shortcut is left
alone and the binding is refused until you release it in System Settings.
On a desktop without KDE's global shortcut service nothing is bound, and the
Hotkeys section shows the commands to bind yourself:

```
ototo --connect "bt:AA:BB:CC:DD:EE:FF"   # a device id from Outputs; a name works too
ototo --vol-up
ototo --vol-down
```

`--section` and `--scheme` open the window on a section in a colour scheme
without saving either, for the screenshot harness. `--config` and `--server`
point it at another settings file or another sound server; `--server
demo:<file>` is an in-memory server over the devices the file describes,
which is what the screenshots are taken over.

## Where things live

| Path | What |
|---|---|
| `$XDG_CONFIG_HOME/ototo/config.json` | your device order, mic links and switches |
| `$XDG_CONFIG_HOME/io.ushineko.ototo/settings.json` | the window's colour scheme, font and layout |

`$OTOTO_CONFIG` overrides the first. A `config.json` written by the PyQt6
program is read as it is: the keys are the same.

## Configuration

| Key | Default | Effect |
|---|---|---|
| `device_priority` | `[]` | The auto-switch order, highest first. `bt:<MAC>` for a Bluetooth device, the sink name for anything else. |
| `auto_switch` | `false` | Switch to the highest-priority connected output automatically. |
| `device_names` | `{}` | Written by ototo: the name each wired device in `device_priority` had when last connected, for its row while it is away. |
| `mic_links` | `{}` | Priority id to `auto`, `default` or a source name. Absent means `auto`. |
| `arctis_idle_minutes` | `0` | Headset idle disconnect; 0 is never. |
| `osd_enabled` | `true` | Show the volume indicator. |
| `osd_hold_ms` | `2500` | How long the indicator stays after the last change. A switch of output, and a message from a key, are held 1500 ms longer. |
| `hotkey_in_osd` | `false` | Show what a key of your own says while it works — "Connecting to ..." and why a switch failed — in the indicator instead of sending a desktop notification. The switch itself follows `switch_in_osd`. |
| `call_levels_notify` | `true` | When an app joins a call, send a desktop notification with its playback and mic levels. |
| `call_levels_in_osd` | `false` | When an app joins a call, show its levels in the indicator. Both can be on. |
| `call_low_percent` | `30` | The level, in percent, under which a call's playback or mic is shown as `LOW`. |
| `switch_notifications` | `true` | Notify on an automatic switch. Failures are always reported. |
| `loopback_enabled` | `false` | Play the line-in source through the current output. |
| `move_streams` | `true` | Move playing audio to the new output on a switch. |

## Project layout

```
cmd/ototo/            the binary: flags, --status, and the window
internal/core/        every operation, headless: request in, result out
internal/audio/       the PulseAudio native protocol client (pure Go)
internal/config/      the settings document
internal/gui/         the window: fynedesygn's shell, this program's sections
internal/buildinfo/   version and commit, stamped by the Makefile
packaging/            desktop entry, icon, Arch PKGBUILD
tools/                screenshot harness
specs/                the design of record
```

## Testing

```
make test         # headless; the audio test skips where no sound server listens
make lint         # golangci-lint, pinned and checksum-verified on first run
make screenshots  # refresh docs/screenshots.md's images (KDE/Wayland; kdotool and spectacle)
```

The screenshots are taken over a demo sound server of invented devices, in a
throwaway home and runtime directory, so nothing of the machine that takes
them appears in the repository. They live on a page of their own,
[docs/screenshots.md](docs/screenshots.md), so the README embedded in the
window does not carry pictures of the window.

## Changelog

### 0.1.8 (2026-11-24)

- **The Bluetooth headset no longer goes silent after a restart or a
  reconnect** (#52). 0.1.7 wired its stereo bridge to a headset that Bluetooth
  was not yet streaming to, and a headset woken that way played nothing while
  every reading said it was playing. `ototo` now lets JamesDSP wake the
  headset directly, the way 0.1.6 played it, and moves it onto the bridge once
  BlueZ reports the headset's A2DP stream active, about a tenth of a second
  later. Handsfree is wired as in 0.1.7.

### 0.1.7 (2026-11-21)

- **A call no longer goes silent** (#48). JamesDSP outputs nothing into the
  single mono port a Bluetooth headset has in handsfree
  ([JDSP4Linux #298](https://github.com/Audio4Linux/JDSP4Linux/issues/298)), and
  WirePlumber stopped putting a stereo node in front of that port in 0.5.14, so
  a call took the audio with it. `ototo` now runs its own stereo bridge (a
  `pw-loopback`), plays JamesDSP into it and links it to the headset: paired
  FL/FR on A2DP, both channels summed into the mono port on handsfree, re-linked
  whenever a call switches the profile. The bridge drops to half level while it
  feeds the mono port, because summing two channels into one clipped. Without
  `pw-loopback` the previous direct route is used and the failure is reported
  once.

### 0.1.6 (2026-10-31)

- **A USB device is named by what it says it is** (#41). PipeWire names a
  USB device from the USB ID database by the chip's ids, so a UGREEN BT701
  transmitter appeared as "Cambridge Silicon Radio, Ltd Mpow HC5 Headset in
  charging mode", and a CUBILUX CB5 carried Realtek's name. Where the
  device's own name disagrees with the database, the row uses the device's,
  without the chip maker. PCI devices and devices that agree are unchanged.
- **A disconnected device keeps its name** (#42). A USB or HDMI device in
  your order whose sink is gone was listed by its sink name
  (`alsa_output.pci-…hdmi-stereo-extra1 [Disconnected]`). It is now listed
  by the name it had when last connected, which ototo keeps under
  `device_names` in `config.json`.
- **The Outputs table fills the window, and the buttons stay on screen**
  (#43). The table was pinned at a fixed height below the cards, so the
  section was taller than the window: the page scrolled, Switch to and the
  other buttons could scroll away, and the table's scrollbar counted rows
  below the window's edge. The table now takes the height left below the
  controls, down to about four rows.

### 0.1.5 (2026-10-20)

- **The indicator's window rule no longer deletes your other window rules on
  Plasma 6.8** (#38). Ticking "Install the indicator's window rule" wrote the
  rule over whatever rule KWin kept first and left a list that KWin 6.8 read
  as the only rule to keep, so every other rule in `kwinrulesrc` was deleted,
  hayami's included, and hayami's install did the same to ototo's. The box
  also unticked itself once KWin had rewritten the file. Fixed in fynedesygn
  0.1.107, which ototo now builds against.

### 0.1.4 (2026-10-06)

- **A key of your own can speak in the indicator.** "On a hotkey" in
  Settings sends what a key press says while it works — "Connecting to ..."
  for a Bluetooth device, and why a switch failed — to the volume indicator
  instead of the desktop's notification service. The message takes the
  device line over the volume the panel already shows; a failure draws in
  the warning colour. Off by default, and a key pressed while ototo is not
  running still notifies, because that process has no indicator to draw in.
  The switch at the end of the same key press follows "On an automatic
  switch", as before.
- **The indicator's display time is a setting.** `osd_hold_ms`, 2.5 s by
  default rather than the 1.5 s that was hard-coded, chosen in Settings. A
  switch of output and a message are held 1.5 s longer than that, so one
  choice moves both.
- **Moving a device up or down no longer blanks the list.** Every rebuild
  of Outputs selected the row in a table that had no size yet, and the
  table went on drawing from where that left it: every row above the
  selection empty. A move also rebuilt the section twice, which was the
  flash; it now redraws the table in place and the row moves at once.

### 0.1.3 (2026-09-25)

- **A Hotkeys section.** A key per device, keys of your own for the volume
  steps, and the volume keys switch, moved here from Settings. The keys
  live in the settings file; "Restore stock keys" unbinds every one and
  gives back what each replaced, the volume keys included, and "Use my
  keys" puts them all back. Keys bound from the command line before this
  are adopted into the settings the first time the section reads them. On
  a desktop that is not KDE Plasma the section is a page of the commands
  to bind yourself, editable and saved, with the running binary's own path.
- **Binding a key is done under a shortcut block** so a key press cannot
  land in KGlobalAccel while a shortcut is half registered, which crashed
  kwin_wayland. Taking a key releases every stale holder of it, and the
  bound state is read from the live registry.
- **The service cache is rebuilt after writing a shortcut** (kbuildsycoca),
  so a bound key launches at once instead of doing nothing until KDE next
  notices the change.
- **A volume key steps from the level ototo aims at**, not the sink's own
  reading, so a Bluetooth headset that reports its volume back slowly and
  in coarse steps (AirPods) no longer jumps the volume forward and back.

- On a disconnect the indicator no longer names JamesDSP for a moment
  before the device the switch lands on: a floating filter is no output,
  so a server event while it floats shows nothing, and the switch that
  follows shows the next device.

- The switch sound waits for the route: it plays once the server reports
  the new default and, through JamesDSP, once the graph reports the filter
  linked to the new device, and it plays into the device's own sink, so it
  is no longer lost in a sink that is still being rewired. For a device
  that just appeared, such as headphones that just connected, the sound is
  scheduled for later instead, "After a device connects, wait seconds" in
  Settings, 5 by default: their Bluetooth transport is not active until a
  second after the sink exists, a stream played meanwhile goes by unheard,
  and headphones such as the Sony WH-1000XM6 render nothing for a few
  seconds more, with nothing on the bus to mark the moment they do. Other
  headphones may need more, or none; the number is fitted to the Sonys.
- The sound plays to its end. Playback asked the server to drain before the
  clip had been handed over, so it returned after about a second whatever
  the length and closed the stream on the rest; nothing was lost while the
  chime was the whole clip, and everything was once silence went in front.
- A switch holds the indicator for 3 s, twice a key press's 1.5 s.
- The built-in chime is a low boop, a falling tone around 150 Hz played the
  way a synth bass plays a note, so it is not mistaken for the desktop's own
  notification sounds, which are bright.

### 0.1.2

- **A sound on a switch.** "Play a sound when the output switches" in
  Settings: a short built-in chime, or a WAV file of your own, played on the
  device that just became the output, over the sound server and without a
  subprocess.
- **About holds the README**, with a diagram of how the audio is routed,
  rendered at development time and embedded. The screenshots are a page of
  their own, `docs/screenshots.md`, linked from the README by its GitHub
  address, so the copy in the window links there too.

### 0.1.1

- **The launcher entry runs ototo.** It said `Exec=ototo-gui`, the binary from
  before the two became one, so the menu entry and a taskbar pin ran nothing.
  The 0.1.0 tarball and Arch package carried it.
- **Keys of your own.** `ototo --desktop bind Meta+A --connect "AirPods Pro"`
  registers a command shortcut that runs ototo and releases a custom shortcut
  that held the key; `--desktop unbind` removes it. The original's "Copy
  Hotkey Command" left the shortcut for you to make.
- **Connect brings a Bluetooth device up without switching.** It did what
  Switch to does; now it connects and waits for the sink, and the order or
  Switch to decides what plays.
- **Screenshots** over a demo sound server, `--server demo:<file>`, so the
  README shows invented devices. The README says what is mandatory, where
  this was tested, and that JamesDSP is not required.

### 0.1.0

The port, complete enough to replace the original on the desktop it was
written for. The behaviour is the original's, function for function; the
differences are the ones below.

- **One binary, in the tray.** The window on fynedesygn's shell: Outputs,
  Microphone, Settings, Appearance and About. `--vol-up`, `--vol-down` and
  `--connect` are answered by the running window; `--status` prints the
  machine for a bug report.
- **No `pactl`, no Python, no Qt.** The sound server is reached over the
  PulseAudio native protocol, which PipeWire serves; BlueZ, notifications and
  KWin over D-Bus. `pw-link` and `headsetcontrol` are the two subprocesses,
  both optional.
- **Switching as the original did it.** Priority auto-switching every five
  seconds, JamesDSP rewired so effects survive a switch with the circuit
  breaker and the floating repair, the microphone following by device, a
  Bluetooth device connected and waited for before the switch.
- **The indicator is one panel.** The icon, the level, the meter and the
  device name, placed on the screen the pointer is on, gone after a moment.
  A switch can show there instead of a notification. The text size and the
  font are settings, and the font chooser previews the indicator itself.
- **The desktop, on request.** Autostart, the indicator's window rule and
  the volume keys are switches in Settings and `--desktop install`. The keys
  are taken through kglobalaccel with what held them recorded, and given back
  when turned off; the original left that step to the user.
- **The line-in loopback**, through the systemd unit when it exists, else a
  `pw-loopback` child, with the source selectable when there is more than
  one.

## License

MIT. See [LICENSE](LICENSE).
