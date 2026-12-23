package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/SkYNewZ/sos-vpdive/internal/assistant"
)

// oneSurface lists the tools only one assistant has, each an owner decision
// or pending in the parity plan.
var oneSurface = map[string]surface{
	"read_fiche":             surfaceAssistant,
	"comite_member_requests": surfaceAssistant,

	"comite_get_capture":      surfaceMCP,
	"comite_list_tickets":     surfaceMCP,
	"comite_get_ticket":       surfaceMCP,
	"comite_ticket_stats":     surfaceMCP,
	"comite_list_memberships": surfaceMCP,
	"comite_list_anomalies":   surfaceMCP,
	"comite_import_status":    surfaceMCP,
	"comite_search_licences":  surfaceMCP,
}

// A colleague on the in-app assistant and a member connected over MCP read
// the same tools, with the same arguments and descriptions.
func TestToolParity(t *testing.T) {
	e, tok := mcpEnv(t, withRegister(&fakeRegister{}))
	list, err := e.session(t, tok.AccessToken).ListTools(context.Background(), nil)
	require.NoError(t, err)
	tb := &toolbox{s: e.srv, c: &assistant.Conversation{}}
	inApp := map[string]assistant.Tool{}
	for _, def := range tb.callable().Defs {
		inApp[def.Name] = def
	}
	seen := map[string]surface{}
	for _, tool := range list.Tools {
		def, both := inApp[tool.Name]
		if !both {
			seen[tool.Name] = surfaceMCP
			continue
		}
		delete(inApp, tool.Name)
		schema, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		assert.JSONEq(t, string(schema), string(def.InputSchema), tool.Name)
		assert.True(t, strings.HasPrefix(tool.Description, def.Description), tool.Name)
	}
	for name := range inApp {
		seen[name] = surfaceAssistant
	}
	assert.Equal(t, oneSurface, seen)
}
