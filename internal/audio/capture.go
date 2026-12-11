package audio

import (
	"fmt"
	"strconv"

	"github.com/jfreymuth/pulse/proto"
)

// noIndex is PA_INVALID_INDEX: a source that monitors no sink says this.
const noIndex = ^uint32(0)

// SourceOutput is one capture stream: an app recording from an input
// (spec 008 R1.2).
type SourceOutput struct {
	Index  uint32
	Source uint32
	// App is application.name; PID is application.process.id, 0 when not
	// given.
	App string
	PID int
	// Mute and VolumePercent are the stream's own, not its source's.
	Mute          bool
	VolumePercent int
	// Monitor says the stream records a sink's monitor, which is a
	// recorder or a visualiser, not a microphone.
	Monitor bool
}

// SourceOutputs lists every capture stream. The source list is read too, to
// tell a stream on a sink's monitor from one on a microphone.
func (c *Client) SourceOutputs() ([]SourceOutput, error) {
	var sources proto.GetSourceInfoListReply
	if err := c.c.Request(&proto.GetSourceInfoList{}, &sources); err != nil {
		return nil, fmt.Errorf("list the inputs: %w", err)
	}
	monitors := map[uint32]bool{}
	for _, s := range sources {
		monitors[s.SourceIndex] = s.MonitorSourceIndex != noIndex || properties(s.Properties)["device.class"] == "monitor"
	}
	var r proto.GetSourceOutputInfoListReply
	if err := c.c.Request(&proto.GetSourceOutputInfoList{}, &r); err != nil {
		return nil, fmt.Errorf("list the capture streams: %w", err)
	}
	out := make([]SourceOutput, 0, len(r))
	for _, s := range r {
		props := properties(s.Properties)
		out = append(out, SourceOutput{
			Index: s.SourceOutpuIndex, Source: s.SourceIndex,
			App: props["application.name"], PID: processID(props),
			Mute: s.Muted, VolumePercent: Percent(s.ChannelVolumes),
			Monitor: monitors[s.SourceIndex],
		})
	}
	return out, nil
}

// AllSources lists every input with its mute and volume, monitors included,
// so a capture stream's source is found whatever it is.
func (c *Client) AllSources() ([]Device, error) {
	var r proto.GetSourceInfoListReply
	if err := c.c.Request(&proto.GetSourceInfoList{}, &r); err != nil {
		return nil, fmt.Errorf("list the inputs: %w", err)
	}
	out := make([]Device, 0, len(r))
	for _, s := range r {
		out = append(out, Device{Index: s.SourceIndex, Name: s.SourceName, Description: s.Device,
			Properties: properties(s.Properties), Mute: s.Mute, VolumePercent: Percent(s.ChannelVolumes)})
	}
	return out, nil
}

// processID is application.process.id as a number, 0 when absent or bad.
func processID(props map[string]string) int {
	pid, err := strconv.Atoi(props["application.process.id"])
	if err != nil {
		return 0
	}
	return pid
}
