package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/SkYNewZ/sos-vpdive/internal/telemetry"
)

// langfuseSpans records what the Langfuse exporter would send.
func langfuseSpans(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	mem := tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(telemetry.LangfuseExporter(mem, "test"))))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return mem
}

func langfuseAttrs(s tracetest.SpanStub) map[string]string {
	attrs := map[string]string{}
	for _, a := range s.Attributes {
		attrs[string(a.Key)] = a.Value.String()
	}
	return attrs
}

// The witnesses: an address, a phone number and an IBAN, none of which may
// reach Langfuse; names may (owner decision 2026-12-13).
const (
	langfuseMail  = "PRIVATE.temoin@example.org"
	langfusePhone = "06 12 34 56 78"
	langfuseIBAN  = "FR76 3000 6000 0112 3456 7890 189"
)

func assertNoWitness(t *testing.T, spans tracetest.SpanStubs) {
	t.Helper()
	for _, s := range spans {
		for k, v := range langfuseAttrs(s) {
			for _, witness := range []string{"@example.org", langfusePhone, "3000 6000", "PRIVATE"} {
				assert.NotContains(t, strings.ToUpper(v), strings.ToUpper(witness), "%s %s", s.Name, k)
			}
		}
	}
}

func TestLangfuseAssistantTraceIsMasked(t *testing.T) {
	mem := langfuseSpans(t)
	// A tool name the model made up comes back in the tool's result: the
	// witness then sits in a tool result and in the history the next call sends.
	stub := &streamStub{replies: []string{sseTool(t, "comite_find_member", `{"query":"Hugo Bernard"}`),
		sseTool(t, langfuseMail, `{}`), sseText(t, "Hugo a payé.")}}
	e, cookie := assistantEnv(t, stub, 50)
	e.ask(t, cookie, url.Values{"text": {"Hugo Bernard écrit de " + langfuseMail + ", " + langfusePhone + ", IBAN " + langfuseIBAN}})

	spans := mem.GetSpans()
	assertNoWitness(t, spans)
	byName := map[string][]tracetest.SpanStub{}
	for _, s := range spans {
		byName[s.Name] = append(byName[s.Name], s)
		attrs := langfuseAttrs(s)
		assert.Equal(t, "assistant", attrs["langfuse.trace.name"], s.Name)
		assert.NotEmpty(t, attrs["langfuse.session.id"], s.Name)
		assert.Equal(t, "test", attrs["langfuse.environment"], s.Name)
		assert.Equal(t, spans[0].SpanContext.TraceID(), s.SpanContext.TraceID(), "one trace per question")
	}
	assert.NotContains(t, byName, "POST /assistant/messages", "HTTP spans stay home")
	require.Len(t, byName["assistant.answer"], 1)
	require.Len(t, byName["llm.messages"], 3)
	require.Len(t, byName["assistant.tool"], 2)

	root := byName["assistant.answer"][0]
	assert.False(t, root.Parent.IsValid(), "the root has no parent for Langfuse")
	attrs := langfuseAttrs(root)
	assert.Equal(t, "agent", attrs["langfuse.observation.type"])
	assert.Contains(t, attrs["langfuse.observation.input"], "Hugo Bernard écrit de [email 1]")
	assert.Contains(t, attrs["langfuse.observation.input"], "[téléphone]")
	assert.Contains(t, attrs["langfuse.observation.input"], "[iban]")
	assert.Equal(t, "Hugo a payé.", attrs["langfuse.observation.output"])

	gen := langfuseAttrs(byName["llm.messages"][2])
	assert.Equal(t, "generation", gen["langfuse.observation.type"])
	assert.Equal(t, "test-model", gen["gen_ai.request.model"])
	assert.Contains(t, gen["langfuse.observation.usage_details"], `"input":`)
	assert.Contains(t, gen["langfuse.observation.input"], `"system":`)
	assert.Contains(t, gen["langfuse.observation.input"], "tool_result", "the second call reads the tool's result")
	assert.Contains(t, gen["langfuse.observation.output"], "Hugo a payé.")

	tool := langfuseAttrs(byName["assistant.tool"][0])
	assert.Equal(t, "tool", tool["langfuse.observation.type"])
	assert.JSONEq(t, `{"query":"Hugo Bernard"}`, tool["langfuse.observation.input"])
	assert.Contains(t, tool["langfuse.observation.output"], `"ref":"[email 1]","nom":"Hugo Bernard"`, "a member's handle is their address")
	assert.Contains(t, langfuseAttrs(byName["assistant.tool"][1])["langfuse.observation.output"], "outil inconnu : [email 1]")
	assert.Contains(t, gen["langfuse.observation.input"], `"name":"[email 1]"`, "the made-up name in the history")
}

func TestLangfuseSubmissionTraceIsMasked(t *testing.T) {
	mem := langfuseSpans(t)
	e := newTestEnv(t, withModel(t, &modelStub{answer: choice}, 200), withSummary(t, &modelStub{answer: "Écrire à " + langfuseMail + "."}, 200))
	e.importMembers(t, "members_valid.xlsx")
	v := validRequest(e.formKey(t))
	v.Set("description", "Mon carnet est faux, écrivez à "+langfuseMail+" ou au "+langfusePhone+".")
	e.screen2(t, v)

	spans := mem.GetSpans()
	assertNoWitness(t, spans)
	byName := map[string]tracetest.SpanStub{}
	for _, s := range spans {
		byName[s.Name] = s
		assert.Equal(t, "ticket-suggest", langfuseAttrs(s)["langfuse.trace.name"], s.Name)
	}
	require.Len(t, spans, 3, "the HTTP span stays home")
	root := byName["ticket.suggest"]
	assert.False(t, root.Parent.IsValid())
	assert.Equal(t, "chain", langfuseAttrs(root)["langfuse.observation.type"])
	assert.Contains(t, langfuseAttrs(root)["langfuse.observation.input"], "écrivez à [email 1] ou au [téléphone]")
	for _, name := range []string{"llm.decisions", "summary.messages"} {
		s := byName[name]
		assert.Equal(t, root.SpanContext.SpanID(), s.Parent.SpanID(), name)
		assert.Equal(t, "generation", langfuseAttrs(s)["langfuse.observation.type"], name)
		assert.Contains(t, langfuseAttrs(s)["langfuse.observation.input"], "[email 1]", name)
	}
	assert.Equal(t, "Écrire à [email 1].", langfuseAttrs(byName["summary.messages"])["langfuse.observation.output"])
}
