# 008: An app joining a call shows its playback and mic levels

**Issue**: #55

## Status: COMPLETE

## Executive Summary

WirePlumber restores an app's own mute and level on every stream it opens, so
a stray mute on Teams silenced every later call with nothing on screen to say
so. ototo now watches capture streams, and when an app starts recording from a
microphone it states that app's playback and mic levels, marking `MUTED`
(stream or device) or `LOW`, in a notification, the indicator, or both.
Reviewers should look first at `CallTracker.Joined` and `Levels` in
`internal/core/calls.go`, and the `KindCall` branch of `routingNotifier` in
`internal/gui/indicator.go`.

## Context

WirePlumber's stream-restore saves each app's own volume and mute under its
`application.name` and applies them to every new stream from that app. A mute
or low level set once therefore returns on every later call. The only control
that shows it, the Plasma taskbar's per-app audio indicator or the tray
applet's Applications tab, is there only while the app has a live stream.

On 2026-12-11 Teams for Linux joined calls and switched the headset into
handsfree correctly, but every Teams playback stream started `Mute: yes`. The
call and its join and leave sounds were silent. The mic was healthy: voice
reached Teams' capture stream. The mute had most likely been set by one stray
click on the taskbar indicator in an earlier call. A Teams version rollback was
tried before `pactl list sink-inputs` showed the mute. The PipeWire graph
looked fully healthy throughout (linked, `RUNNING`, not corked).

ototo already watches the sound server and owns an on-screen indicator and the
desktop notifications. This spec has it state an app's levels at the moment
the app joins a call.

## Decisions

- **D1. A call is a capture stream.** An app is treated as joining a call when
  it opens a capture stream (source-output) on a source that is not a monitor.
  Media players, browsers playing video and system sounds open no capture
  stream, so they stay quiet. Capture streams from ototo's own processes, and
  streams with no `application.name` (`pw-loopback` and similar plumbing), are
  ignored.
- **D2. Shown every time, not only when something is wrong** (the user's
  choice on #55). A muted or low level is labelled `MUTED` or `LOW` in the
  text. The warning style (indicator) is used only when one is.
- **D3. Where it shows is configurable**: a desktop notification, the
  indicator, both, or neither. The default is the notification only, because
  this is a check of a silent failure and notification history keeps it.
- **D4. An app is identified by `application.name`.** That is the key
  stream-restore saves the level under, so it matches the thing being warned
  about.
- **D5. Once per call.** An app is announced when its first capture stream
  appears. It is announced again only after it has had no capture stream for
  `callGrace` (10 s). An app that reopens its mic during a call (a device
  change) is not announced twice.
- **D6. The worst stream is reported.** Teams opens several playback streams
  per call. Muted outranks low, and low outranks normal. When the streams
  differ, the text says how many are affected ("MUTED, 3 of 5 streams").
- **D7. A muted device counts.** A stream at 100% into a muted sink or from a
  muted source is still silent. The stream's level is reported, and `MUTED`
  is shown when the stream or its device is muted, naming which.

## Requirements

### R1. Watching capture streams

- R1.1 `audio.Watch` subscribes to source-output events and reports them as
  `FacilitySourceOutput`.
- R1.2 `audio.Client.SourceOutputs()` lists capture streams with index, source
  index, `application.name`, `application.process.id`, mute and volume
  percent (the loudest channel, as `Device.VolumePercent`).
- R1.3 `audio.SinkInput` gains `App`, `Mute` and `VolumePercent`, filled by
  `SinkInputs()`.
- R1.4 `audio.Client.AllSources()` lists every source, monitors included,
  with its mute, so a capture stream's device is found whatever it is.
- R1.5 A server that cannot list streams (the demo server for screenshots,
  and the switching tests' fakes) finds no calls, so screenshot mode is
  unchanged.

### R2. The decision (pure, in `core`)

- R2.1 A `CallTracker` takes a snapshot (sink-inputs, source-outputs, sinks,
  sources, now) and returns the apps that have just joined a call (D1, D5).
- R2.2 Capture streams on a monitor source (`device.class=monitor`, or a name
  ending `.monitor`), from ototo's own process id, or with no
  `application.name` are not calls.
- R2.3 `CallLevels(app, snapshot, lowPercent)` returns the app's playback and
  mic state per D6 and D7: a level, `Muted`/`Low` flags, which side is muted
  (stream or device), the affected and total stream counts, and "no stream"
  when the app has no playback stream.
- R2.4 `lowPercent` comes from `Config.CallLowPercent` (`call_low_percent`),
  default 30; 0 in the file means the default.

### R3. What is said

- R3.1 The text names the app and both levels on one line, for example
  `Teams for Linux joined a call: playback 100%, mic 85%`, or
  `Teams for Linux joined a call: playback MUTED (stream), mic 20% LOW`.
- R3.2 The notification has kind `KindCall`, title `<app> joined a call`, and
  the level line as its body.
- R3.3 In the indicator the line is drawn as a note (spec 003 R3.1), with `bad`
  set when either level is `MUTED` or `LOW`.

### R4. Settings

- R4.1 `Config.CallLevelsNotify bool` (`call_levels_notify`), default true, and
  `Config.CallLevelsInOSD bool` (`call_levels_in_osd`), default false. An
  existing `config.json` without them gets the defaults.
- R4.2 Settings has a row "When an app joins a call" with the choices: Say
  nothing, Send a notification, Show it in the indicator, Both. The row's tip
  explains what counts as a call (D1).
- R4.3 `core.SetSwitches` writes both.

### R5. Wiring

- R5.1 The window's watch loop sends source-output and sink-input events to a
  call check, debounced by `callSettle` (1.5 s) after the first capture
  stream, so the app's playback streams exist when the levels are read.
- R5.2 A failed read is logged at warn level and announces nothing. It never
  shows a level it did not read.

## Acceptance Criteria

- [x] Source-output events reach the watch loop as `FacilitySourceOutput`
  (unit test of `translate`).
- [x] `CallTracker`: the first capture stream announces the app once; more
  capture streams from the same app do not; after all close and `callGrace`
  passes, a new one announces again; a reopen inside `callGrace` does not
  (unit tests with a fake clock).
- [x] Monitor-source captures, ototo's own captures and captures with no
  `application.name` never announce (unit tests).
- [x] `CallLevels`: all streams muted, some muted, low, normal, device muted
  with stream at 100%, no playback stream. Each gives the text in R3.1 (table
  test).
- [x] The four Settings choices map to the two config switches and back, and
  a config without the keys reads with the defaults (unit tests).
- [x] With "Both" chosen, one call sends one `KindCall` notification and one
  `bad` indicator note when a level is muted (routing test with
  `notify.Recorder`).
- [x] On the real sound server, the E2E steps below give the expected result.
- [x] `make lint` and `make test` pass.

## Risks & Assumptions

- Assumption: call apps open a capture stream when joining, and keep it while
  the in-app mute button is on. Teams for Linux 2.34.0 was observed to do so.
  An app that opens its mic only on unmute is announced late. That's accepted.
- Assumption: an app's playback streams carry the same `application.name` as
  its capture stream. They do for Teams (Chromium's PulseAudio client). An
  app that splits them is reported with "no stream" for playback.
- Risk: noise. A voice-assistant or dictation app that holds the mic open
  constantly is announced once per session, since D5 suppresses repeats.
- Shared code: the watch loop and `routingNotifier` gain one branch each. A
  failure in the call check is logged and does not affect switching or the
  volume indicator.
- Rollback: revert the commit, or choose "Say nothing" in Settings. No state
  is written outside `config.json`.

## E2E Test Plan

On njv-cachyos, real PipeWire, the ototo build from this branch running as the
resident instance:

1. Simulated call, normal levels: `parecord --property=application.name=ototo-e2e
   /dev/null &` and `paplay --property=application.name=ototo-e2e <wav>`.
   Expected: one notification `ototo-e2e joined a call: playback 100%, mic
   100%`. Covers AC 2 and 4 on a real server.
2. Same, with the playback stream muted first (`pactl set-sink-input-mute`).
   Expected: `playback MUTED (stream)`. With "Both" set, the indicator also
   shows the line in the warning style.
3. Reopen the capture stream within 10 s. Expected: no second announcement.
   After 10 s with no capture stream, it announces again.
4. A monitor capture (`parecord -d <sink>.monitor`) and a `pw-loopback`.
   Expected: nothing.
5. Real check: a Teams test call with Teams' playback muted through the taskbar
   indicator. Expected: the notification shows `playback MUTED (stream)`
   before the join sound would have played. Judged by the user.

### Results (2026-12-11, steps 1-4)

njv-cachyos, PipeWire 1.6.12, WirePlumber 0.5.19, the branch build running as
the resident instance under `systemd-run --user` with `OTOTO_DEBUG=1`.
Streams were silent playback (`pacat` from `/dev/zero`) and captures from the
CB5 line-in, so no headset changed profile. Notifications were read with
`dbus-monitor` on `org.freedesktop.Notifications.Notify`. Script:
`e2e.sh` (scratchpad, not committed).

| Step | Expected | Observed |
|---|---|---|
| 1. `e2e-normal` plays, then records | one notification, normal levels | `e2e-normal joined a call: playback 100%, mic 100%`, icon `audio-card` |
| 2. `e2e-muted` playback muted, then records | `playback MUTED (stream)` | `e2e-muted joined a call: playback MUTED (stream), mic 100%`, icon `dialog-warning` |
| 3a. `e2e-muted` mic closed, reopened 4 s later | no second notification | none |
| 3b. `e2e-normal` ends its call, records again 12 s later | announced again | `e2e-normal joined a call: playback 100%, mic 100%` |
| 4. capture on the default sink's monitor; a `pw-loopback` | nothing | nothing |

Three notifications in total, which matches the three expected.

Step 5 (2026-12-11, Teams for Linux 2.34.0): the user muted Teams from the
taskbar's audio indicator in one test call and started another. The call
announced the mute as a notification and, with "Both" chosen, in the indicator.
Judged by the user: passed.

### Prod visibility

Not applicable as a deployed service. On a desktop, the result is the
notification history, and ototo's event log lines at debug level
(`call: <app> joined`).
