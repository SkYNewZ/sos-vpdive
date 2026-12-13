package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// LangfuseOptions turns the Langfuse export on when Endpoint is set.
type LangfuseOptions struct {
	Endpoint    string // OTLP/HTTP traces URL
	PublicKey   string // Langfuse's project id
	SecretKey   string
	Environment string
}

// ObservationType is the Langfuse kind of an LLM span.
type ObservationType string

// TraceName names a Langfuse trace: one per user action.
type TraceName string

// Trace names.
const (
	TraceAssistant     TraceName = "assistant"
	TraceTicketSuggest TraceName = "ticket-suggest"
)

// Observation types, as Langfuse names them.
const (
	ObservationAgent      ObservationType = "agent"
	ObservationChain      ObservationType = "chain"
	ObservationGeneration ObservationType = "generation"
	ObservationTool       ObservationType = "tool"
)

const (
	langfusePrefix  = "langfuse."
	attrType        = attribute.Key("langfuse.observation.type")
	attrRoot        = attribute.Key("langfuse.root")
	attrTraceName   = attribute.Key("langfuse.trace.name")
	attrSession     = attribute.Key("langfuse.session.id")
	attrEnvironment = attribute.Key("langfuse.environment")
	attrInput       = attribute.Key("langfuse.observation.input")
	attrOutput      = attribute.Key("langfuse.observation.output")
	attrUsage       = attribute.Key("langfuse.observation.usage_details")
	attrCost        = attribute.Key("langfuse.observation.cost_details")
	attrModel       = attribute.Key("gen_ai.request.model")
	contentLimit    = 32 << 10
)

type llmTrace struct {
	name    TraceName
	session string
}

type llmTraceKey struct{}

// LLMRoot starts a Langfuse trace: the span started with the returned option
// is its root, named name, and every LLM span under ctx carries name and
// session, as Langfuse wants them on each span.
func LLMRoot(ctx context.Context, name TraceName, session string, typ ObservationType) (context.Context, trace.SpanStartOption) {
	ctx = context.WithValue(ctx, llmTraceKey{}, llmTrace{name: name, session: session})
	return ctx, trace.WithAttributes(append(llmAttributes(ctx, typ), attrRoot.Bool(true))...)
}

// LLM marks the span started with it as an observation of the Langfuse
// trace of ctx.
func LLM(ctx context.Context, typ ObservationType) trace.SpanStartOption {
	return trace.WithAttributes(llmAttributes(ctx, typ)...)
}

func llmAttributes(ctx context.Context, typ ObservationType) []attribute.KeyValue {
	attrs := []attribute.KeyValue{attrType.String(string(typ))}
	if t, ok := ctx.Value(llmTraceKey{}).(llmTrace); ok {
		attrs = append(attrs, attrTraceName.String(string(t.name)))
		if t.session != "" {
			attrs = append(attrs, attrSession.String(t.session))
		}
	}
	return attrs
}

// SetLLMInput records what an LLM span read. The caller masks it first:
// it goes to Langfuse as is, cut at contentLimit.
func SetLLMInput(span trace.Span, v any) { setContent(span, attrInput, v) }

// SetLLMOutput records what an LLM span produced, masked by the caller.
func SetLLMOutput(span trace.Span, v any) { setContent(span, attrOutput, v) }

func setContent(span trace.Span, key attribute.Key, v any) {
	if !span.IsRecording() {
		return
	}
	var text string
	switch v := v.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			text = fmt.Sprintf("unencodable %T", v)
		} else {
			text = string(data)
		}
	}
	span.SetAttributes(key.String(capContent(text)))
}

func capContent(text string) string {
	if len(text) <= contentLimit {
		return text
	}
	cut := contentLimit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…[tronqué]"
}

// Usage is what a generation used, as Langfuse's usage_details names it.
type Usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read_input_tokens,omitempty"`
	CacheWrite int `json:"cache_creation_input_tokens,omitempty"`
}

// SetLLMUsage records a generation's model, tokens and, when known
// (costUSD > 0), its cost: Langfuse has no price for every model.
func SetLLMUsage(span trace.Span, model string, u Usage, costUSD float64) {
	usage, err := json.Marshal(u)
	if err != nil {
		return
	}
	span.SetAttributes(attrModel.String(model), attrUsage.String(string(usage)))
	if costUSD > 0 {
		span.SetAttributes(attrCost.String(fmt.Sprintf(`{"total":%g}`, costUSD)))
	}
}

func newLangfuseExporter(ctx context.Context, o LangfuseOptions) (sdktrace.SpanExporter, error) {
	exporter, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpointURL(o.Endpoint),
		otlptracehttp.WithHeaders(map[string]string{
			"Authorization":                "Bearer " + o.SecretKey,
			"langfuse-project-id":          o.PublicKey,
			"x-langfuse-ingestion-version": "4",
		}))
	if err != nil {
		return nil, fmt.Errorf("otlp exporter: %w", err)
	}
	return LangfuseExporter(exporter, o.Environment), nil
}

// LangfuseExporter wraps next, which posts to Langfuse, with the filter
// below; tests wrap an in-memory exporter.
func LangfuseExporter(next sdktrace.SpanExporter, environment string) sdktrace.SpanExporter {
	return langfuseExporter{next: next, environment: environment}
}

// langfuseExporter sends Langfuse the LLM spans only. A root loses its
// parent, the HTTP span Langfuse never gets: Langfuse needs a trace's root.
type langfuseExporter struct {
	next        sdktrace.SpanExporter
	environment string
}

func (e langfuseExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	var out []sdktrace.ReadOnlySpan
	for _, s := range spans {
		attrs := s.Attributes()
		if !slices.ContainsFunc(attrs, func(a attribute.KeyValue) bool { return a.Key == attrType }) {
			continue
		}
		root := slices.Contains(attrs, attrRoot.Bool(true))
		out = append(out, span{ReadOnlySpan: s, root: root,
			attrs: append(slices.Clip(attrs), attrEnvironment.String(e.environment))})
	}
	if len(out) == 0 {
		return nil
	}
	return e.next.ExportSpans(ctx, out)
}

func (e langfuseExporter) Shutdown(ctx context.Context) error { return e.next.Shutdown(ctx) }

// withoutLangfuse keeps the langfuse.* attributes, LLM content among them,
// from every other exporter.
type withoutLangfuse struct{ next sdktrace.SpanExporter }

func (e withoutLangfuse) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	out := make([]sdktrace.ReadOnlySpan, len(spans))
	for i, s := range spans {
		attrs := s.Attributes()
		isLangfuse := func(a attribute.KeyValue) bool { return strings.HasPrefix(string(a.Key), langfusePrefix) }
		if !slices.ContainsFunc(attrs, isLangfuse) {
			out[i] = s
			continue
		}
		out[i] = span{ReadOnlySpan: s, attrs: slices.DeleteFunc(slices.Clone(attrs), isLangfuse)}
	}
	return e.next.ExportSpans(ctx, out)
}

func (e withoutLangfuse) Shutdown(ctx context.Context) error { return e.next.Shutdown(ctx) }

// span overrides an exported span's attributes, and its parent for a root.
type span struct {
	sdktrace.ReadOnlySpan

	attrs []attribute.KeyValue
	root  bool
}

func (s span) Attributes() []attribute.KeyValue { return s.attrs }

func (s span) Parent() trace.SpanContext {
	if s.root {
		return trace.SpanContext{}
	}
	return s.ReadOnlySpan.Parent()
}
