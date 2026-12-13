package telemetry

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

type fakeLangfuse struct {
	anyPath bool // a generic collector or Sentry: any OTLP path
	mu      sync.Mutex
	headers http.Header
	spans   []*tracepb.Span
}

func (f *fakeLangfuse) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	var req collector.ExportTraceServiceRequest
	if err != nil || (!f.anyPath && r.URL.Path != "/api/public/otel/v1/traces") || proto.Unmarshal(body, &req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.headers = r.Header.Clone()
	for _, rs := range req.GetResourceSpans() {
		for _, ss := range rs.GetScopeSpans() {
			f.spans = append(f.spans, ss.GetSpans()...)
		}
	}
	w.WriteHeader(http.StatusOK)
}

func attr(s *tracepb.Span, key string) string {
	for _, a := range s.GetAttributes() {
		if a.GetKey() == key {
			if v, ok := a.GetValue().GetValue().(*commonpb.AnyValue_BoolValue); ok && v.BoolValue {
				return "true"
			}
			return a.GetValue().GetStringValue()
		}
	}
	return ""
}

func TestLangfuseGetsTheLLMSpansOnly(t *testing.T) {
	restoreGlobalProvider(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	fake := &fakeLangfuse{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var logs bytes.Buffer
	_, shutdown, err := Setup(context.Background(), NewLogger(&logs, slog.LevelInfo), SentryOptions{}, LangfuseOptions{
		Endpoint: srv.URL + "/api/public/otel/v1/traces", PublicKey: "project-id", SecretKey: "PRIVATE_secret", Environment: "test",
	})
	require.NoError(t, err)
	tracer := otel.Tracer("test")
	ctx, httpSpan := tracer.Start(context.Background(), "POST /assistant")
	ctx, opt := LLMRoot(ctx, "assistant", "conv-1", ObservationAgent)
	ctx, root := tracer.Start(ctx, "assistant.answer", opt)
	SetLLMInput(root, "question [email 1]")
	_, gen := tracer.Start(ctx, "llm.messages", LLM(ctx, ObservationGeneration))
	SetLLMUsage(gen, "claude-test", Usage{Input: 10, Output: 5, CacheRead: 3}, 0.25)
	gen.End()
	root.End()
	httpSpan.End()
	require.NoError(t, shutdown(context.Background()))

	assert.Equal(t, "Bearer PRIVATE_secret", fake.headers.Get("Authorization"))
	assert.Equal(t, "project-id", fake.headers.Get("Langfuse-Project-Id"))
	assert.Equal(t, "4", fake.headers.Get("X-Langfuse-Ingestion-Version"))
	require.Len(t, fake.spans, 2, "the HTTP span stays home")
	byName := map[string]*tracepb.Span{}
	for _, s := range fake.spans {
		byName[s.GetName()] = s
		assert.Equal(t, "assistant", attr(s, "langfuse.trace.name"), s.GetName())
		assert.Equal(t, "conv-1", attr(s, "langfuse.session.id"), s.GetName())
		assert.Equal(t, "test", attr(s, "langfuse.environment"), s.GetName())
	}
	assert.Empty(t, byName["assistant.answer"].GetParentSpanId(), "the root loses the HTTP parent")
	assert.Equal(t, "agent", attr(byName["assistant.answer"], "langfuse.observation.type"))
	assert.Equal(t, "question [email 1]", attr(byName["assistant.answer"], "langfuse.observation.input"))
	g := byName["llm.messages"]
	assert.Equal(t, byName["assistant.answer"].GetSpanId(), g.GetParentSpanId())
	assert.Equal(t, "generation", attr(g, "langfuse.observation.type"))
	assert.Equal(t, "claude-test", attr(g, "gen_ai.request.model"))
	assert.JSONEq(t, `{"input":10,"output":5,"cache_read_input_tokens":3}`, attr(g, "langfuse.observation.usage_details"))
	assert.JSONEq(t, `{"total":0.25}`, attr(g, "langfuse.observation.cost_details"))
	assert.NotContains(t, logs.String(), "trace export failed")
}

func TestOtherExportersNeverGetLangfuseAttributes(t *testing.T) {
	mem := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(withoutLangfuse{mem}))
	ctx, opt := LLMRoot(context.Background(), "assistant", "conv-1", ObservationAgent)
	_, s := tp.Tracer("test").Start(ctx, "assistant.answer", opt)
	SetLLMInput(s, "PRIVATE_question")
	SetLLMUsage(s, "claude-test", Usage{Input: 1}, 0)
	s.End()

	spans := mem.GetSpans().Snapshots()
	require.Len(t, spans, 1)
	for _, a := range spans[0].Attributes() {
		assert.False(t, strings.HasPrefix(string(a.Key), "langfuse."), "%s reached another exporter", a.Key)
	}
	assert.Contains(t, spans[0].Attributes(), attrModel.String("claude-test"), "other attributes stay")
}

func TestLLMContentIsCapped(t *testing.T) {
	mem := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(mem))
	_, s := tp.Tracer("test").Start(context.Background(), "llm.messages")
	SetLLMOutput(s, strings.Repeat("é", contentLimit))
	SetLLMInput(s, map[string]int{"n": 1})
	s.End()

	attrs := mem.GetSpans().Snapshots()[0].Attributes()
	for _, a := range attrs {
		switch a.Key {
		case attrOutput:
			assert.LessOrEqual(t, len(a.Value.AsString()), contentLimit+len("…[tronqué]"))
			assert.True(t, strings.HasSuffix(a.Value.AsString(), "…[tronqué]"))
		case attrInput:
			assert.JSONEq(t, `{"n":1}`, a.Value.AsString())
		}
	}
}

func TestSetupKeepsLangfuseAttributesFromOtherExporters(t *testing.T) {
	restoreGlobalProvider(t)
	collector := &fakeLangfuse{anyPath: true}
	generic := httptest.NewServer(collector)
	defer generic.Close()
	sentry := &fakeLangfuse{anyPath: true}
	sentrySrv := httptest.NewServer(sentry)
	defer sentrySrv.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", generic.URL+"/v1/traces")

	_, shutdown, err := Setup(context.Background(), NewLogger(&bytes.Buffer{}, slog.LevelInfo),
		SentryOptions{DSN: "http://public@" + strings.TrimPrefix(sentrySrv.URL, "http://") + "/42"}, LangfuseOptions{})
	require.NoError(t, err)
	ctx, opt := LLMRoot(context.Background(), "assistant", "conv-1", ObservationAgent)
	_, s := otel.Tracer("test").Start(ctx, "assistant.answer", opt)
	SetLLMInput(s, "PRIVATE_question")
	s.End()
	require.NoError(t, shutdown(context.Background()))

	for name, f := range map[string]*fakeLangfuse{"generic": collector, "sentry": sentry} {
		require.Len(t, f.spans, 1, name)
		for _, a := range f.spans[0].GetAttributes() {
			assert.False(t, strings.HasPrefix(a.GetKey(), "langfuse."), "%s got %s", name, a.GetKey())
		}
	}
}
