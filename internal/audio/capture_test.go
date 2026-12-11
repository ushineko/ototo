package audio

import (
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestCaptureStreamsOnTheLiveServer: a recorder with an application name is
// listed with that name and its own level, and one on a sink's monitor is
// marked as a monitor, on the real sound server (spec 008 R1.2, R2.2).
func TestCaptureStreamsOnTheLiveServer(t *testing.T) {
	skipWithoutServer(t)
	rec, err := exec.LookPath("parecord")
	if err != nil {
		t.Skip("parecord is not installed")
	}
	c, err := Connect("")
	require.NoError(t, err)
	defer func() { _ = c.Close() }()
	srv, err := c.Server()
	require.NoError(t, err)

	start := func(app string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), rec, append([]string{"--raw", "--property=application.name=" + app}, args...)...) //nolint:gosec // test
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	}
	start("ototo-test-mic")
	start("ototo-test-monitor", "-d", srv.DefaultSink+".monitor")

	var mic, mon *SourceOutput
	require.Eventually(t, func() bool {
		list, err := c.SourceOutputs()
		require.NoError(t, err)
		mic, mon = nil, nil
		for i := range list {
			switch list[i].App {
			case "ototo-test-mic":
				mic = &list[i]
			case "ototo-test-monitor":
				mon = &list[i]
			}
		}
		return mic != nil && mon != nil
	}, 5*time.Second, 100*time.Millisecond, "the recorders never appeared")
	require.False(t, mic.Monitor, "a recorder on the default input was taken for a monitor")
	require.NotZero(t, mic.PID)
	require.Equal(t, 100, mic.VolumePercent)
	require.True(t, mon.Monitor, "a recorder on a sink's monitor was not marked")
}
