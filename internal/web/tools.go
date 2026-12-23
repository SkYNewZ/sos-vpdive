package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkYNewZ/sos-vpdive/internal/assistant"
	"github.com/SkYNewZ/sos-vpdive/internal/payments"
	"github.com/SkYNewZ/sos-vpdive/internal/secure"
)

// surface is a reader of the tools: the committee's own assistant, or the
// assistants members connect over MCP.
type surface string

const (
	surfaceBoth      surface = ""
	surfaceAssistant surface = "assistant"
	surfaceMCP       surface = "mcp"
)

// toolSpec describes a tool to the models that call it. Scope is what an MCP
// connection must have been granted. Only keeps the tool to one surface.
type toolSpec struct {
	Name        string
	Title       string
	Description string
	MCPNote     string // what only an MCP client reads after Description
	Scope       string
	Only        surface
}

// tool is one entry of the registry both surfaces are built from.
type tool struct {
	toolSpec

	def    assistant.Tool
	run    func(ctx context.Context, c toolCall, input json.RawMessage) (out any, step string, err error)
	addMCP func(server *mcp.Server)
}

// toolCall is one call of a tool. Caller keys its rate limits: an MCP
// connection, or an account of the in-app assistant.
type toolCall struct {
	s      *Server
	t      *toolbox
	caller string
}

// refusalError is a call the model got wrong, or one the data cannot answer:
// its text goes back as the tool's result, for the model to read.
type refusalError string

func (r refusalError) Error() string { return string(r) }

// defineTool makes a tool whose schemas come from In and Out. step is what
// the resolver reads of a call the in-app assistant made.
func defineTool[In, Out any](s *Server, spec toolSpec, step func(toolCall, In, Out) string,
	run func(toolCall, context.Context, In) (Out, error)) (tool, error) {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		return tool{}, fmt.Errorf("schema of %s: %w", spec.Name, err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return tool{}, fmt.Errorf("schema of %s: %w", spec.Name, err)
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return tool{}, fmt.Errorf("schema of %s: %w", spec.Name, err)
	}
	return tool{
		toolSpec: spec,
		def:      assistant.Tool{Name: spec.Name, Description: spec.Description, InputSchema: raw},
		run: func(ctx context.Context, c toolCall, input json.RawMessage) (any, string, error) {
			refused := spec.Title + " : lecture refusée"
			var (
				in     In
				fields map[string]any
			)
			err := json.Unmarshal(input, &fields)
			if err == nil {
				err = resolved.Validate(fields)
			}
			if err == nil {
				err = json.Unmarshal(input, &in)
			}
			if err != nil {
				return nil, refused, refusalError("paramètres invalides : " + err.Error())
			}
			out, err := run(c, ctx, in)
			if err != nil {
				return nil, refused, err
			}
			return out, step(c, in, out), nil
		},
		addMCP: func(server *mcp.Server) { addMCPTool(s, server, spec, run) },
	}, nil
}

// newTools builds the registry, once: nothing in it depends on the request.
func (s *Server) newTools() ([]tool, error) {
	var (
		out  []tool
		errs []error
	)
	add := func(t tool, err error) {
		out, errs = append(out, t), append(errs, err)
	}
	s.memberTools(add)
	s.ticketTools(add)
	s.clubTools(add)
	if s.licences != nil {
		s.licenceTools(add)
	}
	add(defineTool(s, ficheTool, func(_ toolCall, _ readFicheIn, out ficheResult) string {
		return "Fiche « " + out.Titre + " » lue"
	}, toolCall.readFiche))
	return out, errors.Join(errs...)
}

// toolsOn are the tools of the registry served on one surface.
func (s *Server) toolsOn(where surface) []tool {
	return slices.DeleteFunc(slices.Clone(s.tools), func(t tool) bool { return t.Only != surfaceBoth && t.Only != where })
}

// campaignHandle starts the handle of someone the membership campaign names
// and the members list does not: they have no address.
const campaignHandle = "campagne:"

// personHandle is how a client names p in its later calls: their address,
// or their name's keyed hash, which nobody can compute from a name.
func personHandle(p assistant.Person) string {
	if p.Email != "" {
		return p.Email
	}
	return campaignHandle + base64.RawURLEncoding.EncodeToString(p.NameHash)
}

// person reads a handle back and notes whom the call reads, in the Dossier too.
func (c toolCall) person(ctx context.Context, handle string) (assistant.Person, error) {
	p, err := c.lookup(ctx, handle)
	if err != nil {
		return assistant.Person{}, err
	}
	c.t.who = p.Name
	c.t.found(p)
	return p, nil
}

// lookup reads a handle back. Nothing is kept between calls: the member or
// the campaign line is looked up again each time, so a homonym still reads
// nothing and a handle made up from a name opens nothing.
func (c toolCall) lookup(ctx context.Context, handle string) (assistant.Person, error) {
	handle = strings.TrimSpace(handle)
	if handle == "" {
		return assistant.Person{}, refusalError("adherent attendu : la valeur « ref » d'un candidat de comite_find_member, ou l'adresse mail d'une demande")
	}
	if rest, ok := strings.CutPrefix(handle, campaignHandle); ok {
		return c.campaignPerson(ctx, rest)
	}
	email, err := secure.NormalizeEmail(handle)
	if err != nil {
		return assistant.Person{}, refusalError("adresse mail invalide : elle ne doit pas contenir d'espace")
	}
	matches, err := c.s.memberOf(ctx, email)
	if err != nil {
		return assistant.Person{}, err
	}
	if len(matches) == 0 {
		return assistant.Person{}, refusalError("aucun adhérent à cette adresse dans la liste des membres : cherche la personne par son nom avec comite_find_member")
	}
	m := matches[0]
	view := newProfileView(m.Profile)
	return assistant.Person{Name: strings.TrimSpace(m.FirstName + " " + m.LastName), Email: m.Email, NameHash: m.NameHash,
		Seasons: view.Seasons, Licence: view.Licence, Shared: m.Shared}, nil
}

// campaignPerson is the person of the campaign whose name hash is encoded.
func (c toolCall) campaignPerson(ctx context.Context, encoded string) (assistant.Person, error) {
	unknown := refusalError("référence inconnue : cherche la personne avec comite_find_member")
	hash, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(hash) == 0 {
		return assistant.Person{}, unknown
	}
	n, err := c.s.members.NameCount(ctx, hash)
	if err != nil {
		return assistant.Person{}, err
	}
	if n > 0 {
		return assistant.Person{}, refusalError("cette personne est maintenant dans la liste des membres : cherche-la avec comite_find_member")
	}
	state, _, lines, err := c.s.campaign.NameLines(ctx, hash)
	if err != nil {
		return assistant.Person{}, err
	}
	p := assistant.Person{Name: "personne de la campagne d'adhésion", NameHash: hash}
	switch {
	case state == payments.BlockAmbiguous:
		p.Shared = 2 // a name the campaign holds twice: the tools read nothing
	case len(lines) == 0:
		return assistant.Person{}, unknown
	default:
		p.Name = strings.TrimSpace(lines[0].FirstName + " " + lines[0].LastName)
	}
	return p, nil
}
