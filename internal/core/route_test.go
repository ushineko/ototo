package core

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ushineko/ototo/internal/graph"
)

/*
overlapGraph wraps a bridgeGraph so that two goroutines can call it, and
records the most pw-link calls that were ever in flight at once. Each call
takes a moment, as pw-link does, so two route changes that are not kept
apart overlap.
*/
type overlapGraph struct {
	g       *bridgeGraph
	mu      sync.Mutex
	active  int
	most    int
	callDur time.Duration
}

func (o *overlapGraph) run(ctx context.Context, args ...string) (string, error) {
	o.mu.Lock()
	o.active++
	o.most = max(o.most, o.active)
	o.mu.Unlock()
	time.Sleep(o.callDur)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.active--
	return o.g.run(ctx, args...)
}

// TestTwoSwitchesAtOnceTouchTheGraphOneAtATime (spec 008 R1.1, issue #57):
// a connect's switch and the auto-switch that sees the same new headset
// ran together and interleaved their unlinks and links, which left JamesDSP
// linked to the headset both directly and through the bridge. Two switches
// started together now reach the graph one after the other and end on the
// bridge alone.
func TestTwoSwitchesAtOnceTouchTheGraphOneAtATime(t *testing.T) {
	w, g, _ := bridgeWorld(t, nil)
	o := &overlapGraph{g: g, callDur: 2 * time.Millisecond}
	w.sw.Graph = graph.NewWith(o.run)

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			_, err := w.sw.Switch(context.Background(), SwitchRequest{Request: w.req(), Target: "airpods"})
			errs <- err
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	require.Equal(t, 1, o.most, "the two switches reached the graph at the same time")
	require.True(t, g.linked(brFL, airpods+":playback_FL"))
	require.True(t, g.linked(brFR, airpods+":playback_FR"))
	require.False(t, g.linked(jdspFL, airpods+":playback_FL"), "JamesDSP is also linked to the headset directly")
	require.False(t, g.linked(jdspFR, airpods+":playback_FR"), "JamesDSP is also linked to the headset directly")
	require.False(t, w.sw.BridgeFailed())
}

// TestUpkeepWaitsItsTurnWhileASwitchRuns (spec 008 R1.2): the tick's bridge
// upkeep changes nothing while a switch holds the route, and does its work
// on the next turn once the switch is done.
func TestUpkeepWaitsItsTurnWhileASwitchRuns(t *testing.T) {
	w, g, _ := bridgeWorld(t, nil)
	_, err := w.sw.Switch(context.Background(), SwitchRequest{Request: w.req(), Target: "airpods"})
	require.NoError(t, err)
	g.profile(true) // handsfree: a new MONO port, and the bridge's links are gone
	before := len(g.changes)

	w.sw.routeMu.Lock()
	w.sw.MaintainBridge(context.Background(), w.req())
	require.Len(t, g.changes, before, "the upkeep changed the graph during a switch")
	w.sw.routeMu.Unlock()

	w.sw.MaintainBridge(context.Background(), w.req())
	require.True(t, g.linked(brFL, airpods+":playback_MONO"))
	require.True(t, g.linked(brFR, airpods+":playback_MONO"))
}
