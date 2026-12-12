package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPSkill(t *testing.T) {
	e, tok := mcpEnv(t)
	cs := e.session(t, tok.AccessToken)
	ctx := context.Background()
	caps := cs.InitializeResult().Capabilities
	require.NotNil(t, caps.Resources)
	require.NotNil(t, caps.Tools)
	assert.Contains(t, caps.Extensions, skillsExtension)

	list, err := mcp.CallCustomMethod[*listSkillsParams, *listSkillsResult](ctx, cs, "skills/list", &listSkillsParams{})
	require.NoError(t, err)
	assert.Equal(t, "complete", list.ResultType)
	assert.Equal(t, "public", list.CacheScope)
	assert.Equal(t, skillTTLMs, list.TTLMs)
	require.Len(t, list.Skills, 1)
	sk := list.Skills[0]
	assert.Equal(t, skillURI, sk.URI)
	assert.Equal(t, skillName, sk.Frontmatter["name"])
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
		assert.Contains(t, skillMD, "`"+tool.Name+"`", "the skill describes every tool")
	}
	for _, name := range regexp.MustCompile("`(comite_[a-z_]+)`").FindAllStringSubmatch(skillMD, -1) {
		assert.True(t, tools[name[1]], "the skill names a tool that does not exist: %s", name[1])
	}
}
