package web

import (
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
var skillMD string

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

// mcpInstructions is all a client's model knows of the app before its first
// call: what the data is, where it comes from and how the tools chain.
const mcpInstructions = `Outil de support d'un club de plongée associatif. Les adhérents y déposent des demandes (problème de paiement, de carnet de plongées, d'inscription à une sortie, d'adhésion, de compte) ; le comité bénévole les traite. Ce serveur donne au comité un accès en lecture seule à ces demandes et aux données du club : aucun outil ne modifie quoi que ce soit.

D'où viennent les données. Le club gère ses adhérents, ses sorties et ses paiements dans VPDive, un logiciel tiers. L'outil n'en reçoit que des exports, importés régulièrement : liste des membres, paiements VPDive, encaissements Mollie (paiements en ligne), calendrier des sorties, cartes de plongées (carnets) et campagne d'adhésion. Chaque résultat porte l'état de l'import dont il vient : date de réception, période couverte, et « perime » quand l'import a dépassé son âge maximal. Une donnée absente d'un import n'est pas une donnée inexistante : elle peut être plus récente que l'export, ou hors de sa période. comite_import_status donne la fraîcheur de tous les imports. Les demandes, elles, sont à jour en permanence.

Comment retrouver une personne. Les exports VPDive rattachent les lignes à un nom, pas à un identifiant. comite_find_member cherche une personne et renvoie pour chacune une référence « ref » ; les outils comite_member_* la prennent dans leur champ « adherent ». L'adresse mail d'une demande est une référence valide quand elle correspond à un membre. Un nom porté par plusieurs personnes est un homonyme : ses paiements, ses sorties et son adhésion ne sont pas lisibles, parce qu'on ne peut pas dire à qui les lignes appartiennent.

Formats. Les dates sont au format JJ/MM/AAAA et les heures JJ/MM/AAAA HH:MM, à l'heure de Paris ; les dates passées en paramètre sont au format AAAA-MM-JJ. Les montants sont des textes en euros (« 25,00 € ») ; un solde de carnet négatif dans VPDive signifie qu'il reste du crédit. Les listes sont plafonnées : un champ « tronque » ou « has_more » signale une suite.

Ce qui n'est pas renvoyé. Les numéros de téléphone et les IBAN sont remplacés par [téléphone] et [iban]. Ce masquage ne vaut que pour le texte : une capture d'écran, lue par comite_get_capture, montre tout ce que l'adhérent y a laissé. Les fiches d'aide et les résumés produits par l'assistant intégré de l'outil ne sont pas disponibles ici.`

// newMCPServer builds the server and its tools, once: nothing in it depends
// on the request.
func (s *Server) newMCPServer() (*mcp.Server, error) {
	sk, err := loadSkill()
	if err != nil {
		return nil, err
	}
	caps := &mcp.ServerCapabilities{}
	caps.AddExtension(skillsExtension, map[string]any{})
	server := mcp.NewServer(&mcp.Implementation{Name: "sos-vpdive-comite", Title: "Support du club, côté comité", Version: "1"},
		&mcp.ServerOptions{Instructions: mcpInstructions, Capabilities: caps})
	if err := addSkill(server, sk); err != nil {
		return nil, err
	}
	for _, t := range s.toolsOn(surfaceMCP) {
		t.addMCP(server)
	}
	return server, nil
}

func loadSkill() (skill, error) {
	rest, ok := strings.CutPrefix(skillMD, "---\n")
	if !ok {
		return skill{}, errors.New("SKILL.md has no frontmatter")
	}
	front, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return skill{}, errors.New("SKILL.md frontmatter is not closed")
	}
	var fm map[string]any
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		return skill{}, fmt.Errorf("SKILL.md frontmatter: %w", err)
	}
	if d, ok := fm["description"].(string); fm["name"] != skillName || !ok || strings.TrimSpace(d) == "" {
		return skill{}, fmt.Errorf("SKILL.md frontmatter needs name %q and a description", skillName)
	}
	sum := sha256.Sum256([]byte(skillMD))
	return skill{
		URI: skillURI, Frontmatter: fm,
		Resources: []skillResource{{URI: skillURI, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(skillMD)}},
	}, nil
}

func addSkill(server *mcp.Server, sk skill) error {
	server.AddResource(&mcp.Resource{URI: skillURI, Name: skillName, MIMEType: skillMIME, Size: int64(len(skillMD))},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: skillURI, MIMEType: skillMIME, Text: skillMD}}}, nil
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
