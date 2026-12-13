package assistant

import (
	"encoding/json"

	"go.opentelemetry.io/otel/trace"

	"github.com/SkYNewZ/sos-vpdive/internal/telemetry"
)

// traceCall records one model call on span for Langfuse: the system prompt,
// the messages and the reply, masked again whatever the pipeline did, with
// the thinking text but not its signatures or redacted data.
func (c *Client) traceCall(span trace.Span, k call, rep reply) {
	telemetry.SetLLMInput(span, MaskedJSON(struct {
		System   string          `json:"system"`
		Messages []tracedMessage `json:"messages"`
	}{k.system, tracedMessages(k.messages)}))
	if len(rep.Content) > 0 {
		telemetry.SetLLMOutput(span, MaskedJSON(tracedBlocks(rep.Content)))
	}
	u := rep.Usage
	cost := float64(u.CostMicro(c.prices)) / 1e6
	telemetry.SetLLMUsage(span, c.Model, telemetry.Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}, cost)
}

type tracedMessage struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

func tracedMessages(msgs []Message) []tracedMessage {
	out := make([]tracedMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, tracedMessage{Role: m.Role, Content: tracedBlocks(m.Content)})
	}
	return out
}

func tracedBlocks(blocks []json.RawMessage) []map[string]any {
	out := make([]map[string]any, 0, len(blocks))
	for _, raw := range blocks {
		var b map[string]any
		if json.Unmarshal(raw, &b) != nil {
			continue
		}
		delete(b, "signature")
		if b["type"] == blockRedacted {
			b["data"] = "[redacted]"
		}
		out = append(out, b)
	}
	return out
}

// MaskedJSON is v encoded with Mask applied to each string value, for a
// trace. It is "unmaskable" when that fails: nothing unmasked leaves.
func MaskedJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "unmaskable"
	}
	masked, _, err := MaskJSON(data, nil)
	if err != nil {
		return "unmaskable"
	}
	return string(masked)
}
