# 008: One route change at a time

**Issue**: #57

## Status: COMPLETE

## Executive Summary

When a Bluetooth headset was connected from ototo while the auto-switch also
saw it appear, the two switches rewired the graph at once. JamesDSP was left
playing into the headset both through the stereo bridge and directly, which
doubled the signal and clipped it. Route changes now hold a lock, and
`pw-link`'s `File exists` counts as the link being made, not as a broken
bridge. Reviewers should look first at `routeMu` in `switchTo` and
`MaintainBridge` (`internal/core/switch.go`), then at `classify` and `link` in
`internal/graph/graph.go`.

## Context

On 2026-12-21 a Bluetooth headset (AirPods Pro, A2DP/SBC, ototo 0.1.8, PipeWire
1.6.12) played loud and clipped right after it connected. Each of its playback
ports had two inputs: `ototo_bt_bridge_out` and JamesDSP's own output. The
signal reached it twice, about +6 dB.

The log showed two rewires to the headset 225 ms apart. One came from the
connect request's switch (`switchByName` → `connectAndWait` → `switchTo`), the
other from the auto-switch (`auto.go`, `switchTo`) once the new sink appeared.
After them came `the Bluetooth bridge is unavailable (link ... : exit status
255)`. An earlier connect in the same session, with one rewire, was clean.

Two defects combine:

1. **Route changes are not serialized.** `switchTo` and `MaintainBridge` each
   read the graph, unlink and link with `pw-link`, with nothing stopping
   another from doing the same at the same moment. Two that interleave can
   leave any mixture of their links.
2. **An existing link is reported as a failure.** `pw-link OUT IN` exits 255
   with `failed to link ports: File exists` when that link is already there
   (verified 2026-12-21). `WireBridge` returns it as an error, `bridgeTo`
   takes it as a bridge that cannot be wired, marks the bridge failed and
   relinks JamesDSP directly to the sink, while the other switch has put
   JamesDSP on the bridge.

## Requirements

### R1. Route changes run one at a time

- R1.1 `switchTo` holds a route lock on the `Switcher` for its whole run, so
  a manual switch, a connect's switch and an auto-switch never touch the
  graph at the same time. The second waits and then finds the route already
  right, which the idempotent paths (`WireBridge`'s `sameLinks`,
  `attachBridge`'s `viaBridge`) leave alone.
- R1.2 `MaintainBridge` does not wait for the lock. When a switch holds it,
  that tick or event is skipped, since the switch is already setting the
  route and the next tick will check it.
- R1.3 The route lock is separate from `s.mu`, which guards fields only and
  stays short-held.

### R2. An existing link is not a failure

- R2.1 `runPwLink` maps `pw-link`'s `File exists` refusal to a sentinel
  `graph.ErrLinkExists`.
- R2.2 The link calls in `WireBridge` and `Relink` treat `ErrLinkExists` as
  success: the link that was asked for is there.
- R2.3 Every other `pw-link` failure is reported as before.

## Acceptance Criteria

- [x] `WireBridge` and `Relink` succeed when the runner answers a link with
      `ErrLinkExists` (unit, fake runner).
- [x] `WireBridge` still fails on any other link error (unit, fake runner).
- [x] `runPwLink`'s stderr classification maps `failed to link ports: File
      exists` to `ErrLinkExists` and leaves other stderr alone (unit).
- [x] Two `switchTo` calls to the same Bluetooth sink started together end
      with only the bridge links on the sink and the bridge not marked failed
      (unit, fake graph and server, run under `-race`).
- [x] `MaintainBridge` returns at once, changing nothing, while a switch holds
      the route lock (unit).
- [x] Live, on the development host: a Bluetooth headset connected through ototo
      five times ends each time with exactly one input per playback port
      (`ototo_bt_bridge_out`), no "bridge is unavailable" warning, and clean
      sound by ear.
- [x] `go test -race ./...` and the linter pass.
- [x] `README.md` changelog has the fix under the 0.1.9 heading; `VERSION`,
      the `**Version**` line and the heading agree.

## E2E Test Plan

Environment: the development host, ototo 0.1.9 installed, JamesDSP running, a
Bluetooth headset that is ranked above the wired output.

1. Disconnect the headset, then connect it from ototo (the path that raced
   with the auto-switch). Covers R1.1, R2.
2. `pw-link -l | grep -A3 '^bluez_output'`: want one `|<- ototo_bt_bridge_out`
   per playback port and no `jdsp_` input.
3. `journalctl --user -u <ototo unit> | grep 'bridge is unavailable'`: want
   nothing new.
4. Play loud material, judge by ear: no clipping.
5. Repeat 1–4 five times.

### Results (2026-12-21)

ototo `0.1.9-af7b1d0-dev`, launched through KDE (`kstart --application`), with
AirPods Pro, A2DP/SBC, and PipeWire 1.6.12. Five cycles of `bluetoothctl disconnect` and
`ototo --connect "AirPods Pro"`:

| Check | Result |
|---|---|
| Inputs per AirPods playback port, each cycle | 1 (`ototo_bt_bridge_out`), 5/5 |
| `jdsp_` input on an AirPods port | none, 5/5 |
| `bridge is unavailable` warnings | 0 |
| Loud YouTube by ear | clean |

In none of the five cycles did the auto-switch rewire at the same moment as
the connect, so the live run shows clean connects, not the race itself. The race is
covered by `TestTwoSwitchesAtOnceTouchTheGraphOneAtATime`. With the lock removed
it failed 3/3 (`-count=3`, overlapping `pw-link` calls and data races), and with
it in place it passes under `-race`.

### Prod visibility

Not applicable: a desktop application; the journal lines above are the
observable result.

## Risks & Assumptions

- **Rollback**: reinstall 0.1.8 (`packaging/` artifact from the v0.1.8
  release); no settings or state change.
- **Lock hold time**: `switchTo` can hold the lock for `awaitWake` (up to
  `wakeTimeout`) and `settleRoute`. A switch that queues behind it waits that
  long. Acceptable: switches are human-initiated or 5 s ticks, and the
  previous behaviour was a wrong route, not a fast one.
- **Assumption**: `pw-link`'s refusal text is `File exists` (strerror of
  `EEXIST`). Exit status 255 alone is not taken as "exists", because `pw-link`
  uses it for every failure. A translated message would not match and would
  fall back to today's behaviour (a reported failure), never a silent success;
  R1 alone already prevents this issue's race.
