package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v3"
)

// The committee's workflows, served through the beta Skills over MCP
// extension (SEP-2640): https://modelcontextprotocol.io/extensions/skills/overview
const (
	skillsExtension = "io.modelcontextprotocol/skills"
	skillName       = "sos-vpdive-comite"
	skillURI        = "skill://" + skillName + "/SKILL.md"
	skillTTLMs      = 5 * 60 * 1000
	skillMIME       = "text/markdown"
)

//go:embed SKILL.md
var skillMD []byte

type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skill struct {
	URI         string          `json:"uri"`
	Frontmatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

type skillCacheable struct {
	ResultType string `json:"resultType"`
	TTLMs      int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
}

// skillCache: the file holds no member data, so any cache may share it.
var skillCache = skillCacheable{ResultType: "complete", TTLMs: skillTTLMs, CacheScope: "public"}

type listSkillsParams struct {
	mcp.ParamsBase

	Cursor string `json:"cursor,omitempty"`
}

type listSkillsResult struct {
	mcp.ResultBase
	skillCacheable

	Skills []skill `json:"skills"`
}

type getSkillParams struct {
	mcp.ParamsBase

	URI string `json:"uri"`
}

type getSkillResult struct {
	mcp.ResultBase
	skillCacheable

	Skill skill `json:"skill"`
}

func loadSkill() (skill, error) {
	rest, ok := bytes.CutPrefix(skillMD, []byte("---\n"))
	if !ok {
		return skill{}, errors.New("SKILL.md has no frontmatter")
	}
	front, _, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return skill{}, errors.New("SKILL.md frontmatter is not closed")
	}
	var fm map[string]any
	if err := yaml.Unmarshal(front, &fm); err != nil {
		return skill{}, fmt.Errorf("SKILL.md frontmatter: %w", err)
	}
	if d, ok := fm["description"].(string); fm["name"] != skillName || !ok || strings.TrimSpace(d) == "" {
		return skill{}, fmt.Errorf("SKILL.md frontmatter needs name %q and a description", skillName)
	}
	sum := sha256.Sum256(skillMD)
	return skill{
		URI: skillURI, Frontmatter: fm,
		Resources: []skillResource{{URI: skillURI, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(skillMD)}},
	}, nil
}

func addSkill(server *mcp.Server, sk skill) error {
	server.AddResource(&mcp.Resource{URI: skillURI, Name: skillName, MIMEType: skillMIME, Size: int64(len(skillMD))},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: skillURI, MIMEType: skillMIME, Text: string(skillMD)}}}, nil
		})
	if err := mcp.AddReceivingCustomMethod(server, "skills/list",
		func(context.Context, *mcp.ServerSession, *listSkillsParams) (*listSkillsResult, error) {
			return &listSkillsResult{skillCacheable: skillCache, Skills: []skill{sk}}, nil
		}); err != nil {
		return fmt.Errorf("skills/list: %w", err)
	}
	if err := mcp.AddReceivingCustomMethod(server, "skills/get",
		func(_ context.Context, _ *mcp.ServerSession, p *getSkillParams) (*getSkillResult, error) {
			if p == nil || p.URI != skillURI {
				uri := ""
				if p != nil {
					uri = p.URI
				}
				return nil, mcp.ResourceNotFoundError(uri)
			}
			return &getSkillResult{skillCacheable: skillCache, Skill: sk}, nil
		}); err != nil {
		return fmt.Errorf("skills/get: %w", err)
	}
	return nil
}
