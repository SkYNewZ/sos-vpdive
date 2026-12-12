package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skillSession is session with a client that can send the skills methods.
func (e *testEnv) skillSession(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(e.srv)
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	require.NoError(t, mcp.AddSendingCustomMethod[*listSkillsParams, *listSkillsResult](client, "skills/list"))
	require.NoError(t, mcp.AddSendingCustomMethod[*getSkillParams, *getSkillResult](client, "skills/get"))
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL + mcpPath, HTTPClient: &http.Client{Transport: asCommittee{token}}, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, session.Close()) })
	return session
}

func TestMCPSkill(t *testing.T) {
	e, tok := mcpEnv(t)
	cs := e.skillSession(t, tok.AccessToken)
	ctx := context.Background()
	caps := cs.InitializeResult().Capabilities
	require.NotNil(t, caps.Resources)
	require.NotNil(t, caps.Tools)
	assert.Contains(t, caps.Extensions, skillsExtension)

	list, err := mcp.CallCustomMethod[*listSkillsParams, *listSkillsResult](ctx, cs, "skills/list", &listSkillsParams{})
	require.NoError(t, err)
	assert.Equal(t, "complete", list.ResultType)
	assert.Equal(t, "public", list.CacheScope)
	assert.Positive(t, list.TTLMs)
	require.Len(t, list.Skills, 1)
	sk := list.Skills[0]
	assert.Equal(t, skillURI, sk.URI)
	assert.Equal(t, skillName, sk.Frontmatter["name"])
	assert.Equal(t, sk.Frontmatter["name"], path.Base(path.Dir(strings.TrimPrefix(sk.URI, "skill://"))))
	assert.NotEmpty(t, sk.Frontmatter["description"])

	got, err := mcp.CallCustomMethod[*getSkillParams, *getSkillResult](ctx, cs, "skills/get", &getSkillParams{URI: skillURI})
	require.NoError(t, err)
	assert.Equal(t, sk, got.Skill)
	assert.Equal(t, "complete", got.ResultType)

	read, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: skillURI})
	require.NoError(t, err)
	require.Len(t, read.Contents, 1)
	assert.Equal(t, skillMIME, read.Contents[0].MIMEType)
	text := read.Contents[0].Text
	sum := sha256.Sum256([]byte(text))
	assert.Equal(t, []skillResource{{URI: skillURI, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(text)}}, sk.Resources)

	_, err = mcp.CallCustomMethod[*getSkillParams, *getSkillResult](ctx, cs, "skills/get", &getSkillParams{URI: "skill://other/SKILL.md"})
	var rpcErr *jsonrpc.Error
	require.ErrorAs(t, err, &rpcErr)
	assert.Equal(t, int64(jsonrpc.CodeInvalidParams), rpcErr.Code)
}

func TestMCPSkillNamesOnlyExistingTools(t *testing.T) {
	e, tok := mcpEnv(t, withRegister(&fakeRegister{}))
	list, err := e.session(t, tok.AccessToken).ListTools(context.Background(), nil)
	require.NoError(t, err)
	tools := map[string]bool{}
	for _, tool := range list.Tools {
		tools[tool.Name] = true
		assert.Contains(t, string(skillMD), "`"+tool.Name+"`", "the skill describes every tool")
	}
	for _, name := range regexp.MustCompile("`(comite_[a-z_]+)`").FindAllStringSubmatch(string(skillMD), -1) {
		assert.True(t, tools[name[1]], "the skill names a tool that does not exist: %s", name[1])
	}
}
