package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkYNewZ/sos-vpdive/internal/assistant"
	"github.com/SkYNewZ/sos-vpdive/internal/images"
	"github.com/SkYNewZ/sos-vpdive/internal/secure"
	"github.com/SkYNewZ/sos-vpdive/internal/tickets"
)

// Limits of the request tools.
const (
	ticketsPage    = 50
	ticketsPageMax = 100
	statsMonths    = 12 // months comite_ticket_stats covers by default
	// ticketBudget is what a request may weigh in a conversation of the in-app
	// assistant, which ends past assistant.maxHistory: a long thread loses its
	// oldest messages.
	ticketBudget = 60 << 10
)

// ticketStatuses are the statuses a confirmed request goes through.
var ticketStatuses = []tickets.Status{tickets.StatusTodo, tickets.StatusInProgress, tickets.StatusWaiting, tickets.StatusDone}

// ticketTools are the tools that read the requests. Their descriptions name
// the categories of config/categories.yaml as they are.
func (s *Server) ticketTools(add func(tool, error)) {
	cats := make([]string, len(s.tickets.Catalog.Categories))
	for i, c := range s.tickets.Catalog.Categories {
		cats[i] = c.ID + " (" + c.Label + ")"
	}
	categories := strings.Join(cats, ", ")

	add(defineTool(s, toolSpec{Name: "comite_list_tickets", Title: "Lister les demandes", Scope: scopeRead,
		Description: "Demandes déposées par les adhérents, de la plus récente à la plus ancienne, avec pour chacune sa référence, son demandeur, sa catégorie, son statut, le compte du comité qui la traite, ses dates et le début de sa description. Filtres facultatifs : statuts, catégorie, compte qui traite, demandeur (son adresse ou sa référence), période de dépôt. Statuts : todo (à traiter, personne ne l'a prise), in_progress (en cours), waiting (en attente d'une réponse de l'adhérent), done (fait, close). Catégories : " + categories + ". Pagination par « limit » (50 par défaut, 100 au plus) et « offset » ; « total » compte les demandes de la sélection. Les brouillons jamais envoyés n'apparaissent pas ; une demande close est supprimée après le délai de conservation du club. Aucune recherche plein texte : pour lire une demande en entier, comite_get_ticket."}, func(c toolCall, _ listTicketsIn, out ticketsResult) string {
		read := " lues : " + strconv.Itoa(len(out.Demandes)) + " sur " + strconv.Itoa(out.Total)
		if c.t.who != "" {
			return "Demandes de " + c.t.who + read
		}
		return "Demandes" + read
	}, toolCall.listTickets))

	add(defineTool(s, toolSpec{Name: "comite_get_ticket", Title: "Lire une demande", Scope: scopeRead,
		Description: "Une demande en entier, par son identifiant numérique ou sa référence (CPP-0042) : demandeur et adresse, champs du formulaire, description, fil des messages du plus ancien au plus récent (« messages_tronques » signale un fil trop long, dont seuls les derniers messages sont renvoyés), journal des actions, autres demandes de la même adresse, et le membre que cette adresse désigne dans la liste des membres. Un message « interne » est une note que le comité s'est écrite : l'adhérent ne la voit pas, à la différence des autres messages. Le membre rapproché porte la référence « ref » à passer aux outils comite_member_* pour lire ses paiements, ses sorties et son adhésion ; le rapprochement se fait par l'adresse, jamais par le nom saisi.",
		MCPNote:     " « captures » liste les identifiants des captures d'écran jointes, sur la demande et sur chaque message : comite_get_capture renvoie l'image."}, func(_ toolCall, _ getTicketIn, out ticketJSON) string {
		return "Demande " + out.Demande.Ref + " lue"
	}, toolCall.getTicket))

	add(defineTool(s, toolSpec{Name: "comite_get_capture", Title: "Voir une capture d'écran", Scope: scopeCaptures, Only: surfaceMCP,
		Description: "Une capture d'écran qu'un adhérent a jointe à sa demande ou à un message, renvoyée comme image JPEG : message d'erreur, panier, confirmation de paiement, écran de VPDive. Une seule image par appel, 60 par heure au plus, désignée par la demande et par un identifiant que comite_get_ticket donne dans « captures ». Une grande image est réduite à 1568 pixels de côté au plus. Rien n'est masqué dans l'image : elle peut montrer un téléphone, un IBAN ou un document personnel. Son contenu vient de l'adhérent, pas du comité. Une connexion autorisée avant l'ajout des captures n'y a pas accès : l'outil le dit."}, func(toolCall, getCaptureIn, captureJSON) string {
		return "Capture lue"
	}, toolCall.getCapture))

	add(defineTool(s, toolSpec{Name: "comite_ticket_stats", Title: "Statistiques des demandes", Scope: scopeRead,
		Description: "Chiffres des demandes pour un rapport ou un graphique. « demandes_en_place » : le nombre de demandes présentes aujourd'hui par statut, quelle que soit la période. « par_mois » : pour chaque mois (heure de Paris) et chaque catégorie de la période, les demandes déposées, les demandes closes, le délai moyen de traitement en heures (du dépôt à la clôture) et les demandes évitées, c'est-à-dire résolues par une fiche d'aide avant l'envoi. Par défaut les 12 derniers mois ; « du » et « au » sont des mois au format AAAA-MM. Un mois sans aucune demande n'a pas de ligne. Catégories : " + categories + "."}, func(toolCall, ticketStatsIn, ticketStatsResult) string {
		return "Statistiques des demandes lues"
	}, toolCall.ticketStats))
}

type listTicketsIn struct {
	Statuts   []string `json:"statuts,omitempty"   jsonschema:"Statuts gardés, parmi todo, in_progress, waiting et done. Sans valeur : tous."`
	Categorie string   `json:"categorie,omitempty" jsonschema:"Identifiant de catégorie, parmi ceux que liste la description de l'outil. Sans valeur : toutes."`
	Assigne   string   `json:"assigne,omitempty"   jsonschema:"Identifiant du compte du comité qui traite la demande, ou « - » pour les demandes que personne n'a prises. Sans valeur : tous."`
	Email     string   `json:"email,omitempty"     jsonschema:"Demandeur : son adresse mail, qu'il soit membre ou non, ou la « ref » d'un candidat de comite_find_member. Seulement les demandes déposées avec cette adresse. Un nom est refusé : cherche d'abord la personne avec comite_find_member. Sans valeur : tous."`
	Du        string   `json:"du,omitempty"        jsonschema:"Premier jour de dépôt gardé, au format AAAA-MM-JJ (heure de Paris). Sans valeur : pas de début."`
	Au        string   `json:"au,omitempty"        jsonschema:"Dernier jour de dépôt gardé, inclus, au format AAAA-MM-JJ. Sans valeur : pas de fin."`
	Limit     int      `json:"limit,omitempty"     jsonschema:"Nombre de demandes renvoyées : 50 par défaut, 100 au plus."`
	Offset    int      `json:"offset,omitempty"    jsonschema:"Nombre de demandes à sauter depuis la plus récente : 0 par défaut."`
}

type ticketRowJSON struct {
	ID               int64  `json:"id"                            jsonschema:"Identifiant numérique de la demande, à passer à comite_get_ticket."`
	Ref              string `json:"ref"                           jsonschema:"Référence que l'adhérent connaît, sous la forme CPP-0042."`
	Demandeur        string `json:"demandeur"                     jsonschema:"Prénom et nom saisis par le demandeur."`
	Categorie        string `json:"categorie"                     jsonschema:"Identifiant de la catégorie."`
	CategorieLibelle string `json:"categorie_libelle"             jsonschema:"Nom de la catégorie ; « retiré » signale une catégorie qui n'existe plus."`
	Statut           string `json:"statut"                        jsonschema:"todo, in_progress, waiting ou done."`
	StatutLibelle    string `json:"statut_libelle"                jsonschema:"À traiter, En cours, En attente de l'adhérent ou Fait."`
	Assigne          string `json:"assigne,omitempty"             jsonschema:"Identifiant du compte du comité qui traite la demande ; absent tant que personne ne l'a prise."`
	Deposee          string `json:"deposee_le"                    jsonschema:"Date et heure du dépôt, JJ/MM/AAAA HH:MM."`
	Close            string `json:"close_le,omitempty"            jsonschema:"Date et heure de la clôture ; absent tant que la demande est ouverte."`
	Extrait          string `json:"extrait"                       jsonschema:"Début de la description, 140 caractères au plus."`
	AdherentRepondu  bool   `json:"adherent_a_repondu_en_dernier" jsonschema:"Vrai quand le dernier message visible de l'adhérent est le sien : la demande attend une réponse du comité."`
}

func (s *Server) ticketRowJSON(r tickets.Row) ticketRowJSON {
	return ticketRowJSON{ID: r.ID, Ref: r.Ref, Demandeur: strings.TrimSpace(r.FirstName + " " + r.LastName),
		Categorie: r.Category, CategorieLibelle: s.tickets.Catalog.CategoryLabel(r.Category),
		Statut: string(r.Status), StatutLibelle: r.Status.Label(), Assigne: r.Assignee,
		Deposee: s.formatTime(r.SubmittedAt), Close: s.formatTime(r.ClosedAt), Extrait: r.Excerpt, AdherentRepondu: r.MemberRepliedLast}
}

type ticketsResult struct {
	Total    int             `json:"total"          jsonschema:"Nombre de demandes de la sélection, toutes pages confondues."`
	HasMore  bool            `json:"has_more"       jsonschema:"Vrai quand il reste des demandes après cette page : rappelle avec offset augmenté de limit."`
	Demandes []ticketRowJSON `json:"demandes"       jsonschema:"Demandes de la page, de la plus récente à la plus ancienne."`
	Note     string          `json:"note,omitempty" jsonschema:"Avec un demandeur seulement : ce que la liste ne peut pas contenir, ou pourquoi elle est vide."`
}

// ticketsOf are the requests of the person handle names, and what they leave
// out. An address need not be a member's: anyone may have filed a request.
func (c toolCall) ticketsOf(ctx context.Context, handle string) (rows []tickets.Row, note string, err error) {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(handle), campaignHandle); ok {
		p, err := c.campaignPerson(ctx, rest)
		c.t.who = p.Name
		return nil, "Personne connue par la campagne d'adhésion seulement, sans adresse mail : ses demandes ne peuvent pas être retrouvées.", err
	}
	email, err := secure.NormalizeEmail(handle)
	if err != nil || !validAddress(email) {
		return nil, "", refusalError("adresse mail invalide : donne une adresse complète ou la valeur « ref » d'un candidat de comite_find_member, jamais un nom")
	}
	c.t.who = email
	rows, err = c.s.tickets.ByEmail(ctx, email)
	return rows, "Seules les demandes déposées dans cet outil sont connues : SMS, mails et messages VPDive n'y sont pas.", err
}

// days reads an optional window of Paris days: from is zero without du, to
// (exclusive) without au.
func (s *Server) days(du, au string) (from, to time.Time, err error) {
	refused := refusalError("du et au : format AAAA-MM-JJ, du avant au")
	if du != "" {
		if from, err = time.ParseInLocation(time.DateOnly, du, s.paris); err != nil {
			return from, to, refused
		}
	}
	if au != "" {
		if to, err = time.ParseInLocation(time.DateOnly, au, s.paris); err != nil {
			return from, to, refused
		}
		if to = to.AddDate(0, 0, 1); !to.After(from) {
			return from, to, refused
		}
	}
	return from, to, nil
}

func (c toolCall) listTickets(ctx context.Context, in listTicketsIn) (ticketsResult, error) {
	s := c.s
	statuses := ticketStatuses
	if len(in.Statuts) > 0 {
		statuses = make([]tickets.Status, len(in.Statuts))
		for i, st := range in.Statuts {
			if statuses[i] = tickets.Status(st); !slices.Contains(ticketStatuses, statuses[i]) {
				return ticketsResult{}, refusalError("statut inconnu : todo, in_progress, waiting ou done")
			}
		}
	}
	if in.Categorie != "" && !s.tickets.Catalog.Has(in.Categorie) {
		return ticketsResult{}, refusalError("catégorie inconnue : la description de l'outil liste les identifiants")
	}
	from, to, err := s.days(in.Du, in.Au)
	if err != nil {
		return ticketsResult{}, err
	}
	limit, offset, err := pageOf(in.Limit, in.Offset, ticketsPage, ticketsPageMax)
	if err != nil {
		return ticketsResult{}, err
	}
	var (
		rows []tickets.Row
		note string
	)
	if in.Email != "" {
		rows, note, err = c.ticketsOf(ctx, in.Email)
	} else {
		rows, err = s.tickets.Board(ctx, tickets.Filter{Statuses: statuses, Category: in.Categorie, Assignee: in.Assigne})
	}
	if err != nil {
		return ticketsResult{}, err
	}
	rows = slices.DeleteFunc(rows, func(r tickets.Row) bool {
		return !slices.Contains(statuses, r.Status) || (in.Categorie != "" && r.Category != in.Categorie) ||
			(in.Assigne == tickets.AssigneeNobody && r.Assignee != "") ||
			(in.Assigne != "" && in.Assigne != tickets.AssigneeNobody && r.Assignee != in.Assigne) ||
			!within(r.SubmittedAt, from, to)
	})
	slices.SortStableFunc(rows, func(a, b tickets.Row) int {
		return cmp.Or(b.SubmittedAt.Compare(a.SubmittedAt), cmp.Compare(b.ID, a.ID))
	})
	out := ticketsResult{Total: len(rows), Demandes: []ticketRowJSON{}, Note: note}
	rows, out.HasMore = pageSlice(rows, limit, offset)
	for _, r := range rows {
		out.Demandes = append(out.Demandes, s.ticketRowJSON(r))
		if in.Email != "" {
			c.t.addSource(ticketSource(r.Ref, r.ID))
		}
	}
	if in.Email == "" {
		c.t.addSource(assistant.Source{Label: "Demandes", Link: "/"})
	}
	return out, nil
}

// ticketSource links to a request an answer read.
func ticketSource(ref string, id int64) assistant.Source {
	return assistant.Source{Label: ref, Link: "/demandes/" + strconv.FormatInt(id, 10)}
}

type getTicketIn struct {
	Demande string `json:"demande" jsonschema:"Identifiant numérique de la demande (son champ « id »), ou sa référence sous la forme CPP-0042."`
}

type champJSON struct {
	Champ  string `json:"champ"  jsonschema:"Nom du champ du formulaire."`
	Valeur string `json:"valeur" jsonschema:"Ce que le demandeur a saisi ou choisi."`
}

type messageJSON struct {
	Le       string  `json:"le"                 jsonschema:"Date et heure du message, JJ/MM/AAAA HH:MM."`
	Auteur   string  `json:"auteur"             jsonschema:"« adhérent », ou le nom et la fonction du membre du comité qui a écrit."`
	Adherent bool    `json:"de_l_adherent"      jsonschema:"Vrai quand le message vient de l'adhérent."`
	Interne  bool    `json:"interne"            jsonschema:"Vrai pour une note que le comité s'est écrite : l'adhérent ne la voit pas."`
	Texte    string  `json:"texte"              jsonschema:"Texte du message."`
	Captures []int64 `json:"captures,omitempty" jsonschema:"Identifiants des captures d'écran jointes au message, à passer à comite_get_capture ; absent sans capture."`
}

type journalJSON struct {
	Le        string `json:"le"        jsonschema:"Date et heure de l'action, JJ/MM/AAAA HH:MM."`
	Par       string `json:"par"       jsonschema:"Qui a agi : un membre du comité, « l'adhérent », ou « automatique »."`
	Evenement string `json:"evenement" jsonschema:"Ce qui s'est passé : demande envoyée, prise en charge, réponse, mise en attente, clôture, etc."`
}

type ticketJSON struct {
	Demande          ticketRowJSON   `json:"demande"                     jsonschema:"La demande, avec les champs de comite_list_tickets."`
	Email            string          `json:"email"                       jsonschema:"Adresse mail du demandeur. Quand elle désigne un membre, c'est aussi la référence « adherent » des outils comite_member_*."`
	Champs           []champJSON     `json:"champs"                      jsonschema:"Champs du formulaire propres à la catégorie de la demande."`
	Description      string          `json:"description"                 jsonschema:"Texte de la demande, tel que le demandeur l'a écrit."`
	Captures         []int64         `json:"captures,omitempty"          jsonschema:"Identifiants des captures d'écran envoyées avec le formulaire, à passer à comite_get_capture ; absent sans capture. Celles des messages sont dans « messages »."`
	Messages         []messageJSON   `json:"messages"                    jsonschema:"Fil des messages, du plus ancien au plus récent, notes internes comprises."`
	MessagesTronques bool            `json:"messages_tronques,omitempty" jsonschema:"Vrai quand le fil est trop long pour une réponse (environ 60 Kio) : seuls les derniers messages sont renvoyés, avec leurs captures."`
	Journal          []journalJSON   `json:"journal"                     jsonschema:"Journal des actions sur la demande, de la plus ancienne à la plus récente."`
	AutresDemandes   []ticketRowJSON `json:"autres_demandes"             jsonschema:"Autres demandes déposées avec la même adresse : les ouvertes d'abord, puis des plus récentes aux plus anciennes."`
	Adherent         *candidate      `json:"adherent,omitempty"          jsonschema:"Le membre que l'adresse de la demande désigne dans la liste des membres ; absent quand elle n'y figure pas."`
}

// ticketID reads the id or the ref of a request.
func (c toolCall) ticketID(ctx context.Context, raw string) (int64, error) {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return id, nil
	}
	if !refPattern.MatchString(raw) {
		return 0, refusalError("demande attendue : un identifiant numérique ou une référence sous la forme CPP-0042")
	}
	return c.s.tickets.IDByRef(ctx, raw)
}

func (c toolCall) getTicket(ctx context.Context, in getTicketIn) (ticketJSON, error) {
	s := c.s
	id, err := c.ticketID(ctx, in.Demande)
	var (
		d      *tickets.Detail
		row    tickets.Row
		others []tickets.Row
	)
	if err == nil {
		d, err = s.tickets.Detail(ctx, id)
	}
	if err == nil {
		row, err = s.tickets.Row(ctx, id)
	}
	if err == nil {
		others, err = s.tickets.Others(ctx, id)
	}
	if errors.Is(err, tickets.ErrNotFound) {
		return ticketJSON{}, refusalError("aucune demande ne porte cet identifiant ou cette référence : cherche-la avec comite_list_tickets")
	}
	if err != nil {
		return ticketJSON{}, err
	}
	// Summary, SuggestedCategory and KBIDs are the app's own model output:
	// none of them leaves by this tool.
	out := ticketJSON{Demande: s.ticketRowJSON(row), Email: d.Email, Description: d.Description, Captures: captureIDs(d.Captures),
		Champs: []champJSON{}, Messages: []messageJSON{}, Journal: []journalJSON{}, AutresDemandes: []ticketRowJSON{}}
	for _, f := range s.tickets.Catalog.Display(d.Fields) {
		out.Champs = append(out.Champs, champJSON{Champ: f.Label, Valeur: f.Value})
	}
	messages := make([]messageJSON, 0, len(d.Messages))
	for _, m := range d.Messages {
		author := "adhérent"
		if !m.FromMember {
			author = s.tickets.AccountName(m.Author)
		}
		messages = append(messages, messageJSON{Le: s.formatTime(m.CreatedAt), Auteur: author, Adherent: m.FromMember, Interne: m.Internal, Texte: m.Body, Captures: captureIDs(m.Captures)})
	}
	for _, e := range d.Events {
		out.Journal = append(out.Journal, journalJSON{Le: s.formatTime(e.CreatedAt), Par: s.actorName(e.Actor), Evenement: s.tickets.Describe(e)})
	}
	for _, r := range others {
		out.AutresDemandes = append(out.AutresDemandes, s.ticketRowJSON(r))
	}
	matches, err := s.memberOf(ctx, d.Email)
	if err != nil {
		return ticketJSON{}, err
	}
	if len(matches) > 0 {
		m := c.t.candidateOf(matches[0])
		out.Adherent = &m
	}
	if err := out.keepLatest(messages); err != nil {
		return ticketJSON{}, err
	}
	c.t.addSource(ticketSource(d.Ref, id))
	return out, nil
}

// keepLatest puts the last of messages in t, one at least, as many as
// ticketBudget holds with the rest of t.
func (t *ticketJSON) keepLatest(messages []messageJSON) error {
	size, err := historySize(t)
	if err != nil {
		return err
	}
	first := len(messages)
	for first > 0 {
		n, err := historySize(messages[first-1])
		if err != nil {
			return err
		}
		if size += n; size > ticketBudget && first < len(messages) {
			break
		}
		first--
	}
	t.Messages, t.MessagesTronques = messages[first:], first > 0
	return nil
}

// historySize is what v weighs in a conversation's history, where a tool's
// result is a JSON document inside a JSON string: its quotes, line breaks and
// angle brackets are escaped twice.
func historySize(v any) (int, error) {
	raw, err := json.Marshal(v)
	if err == nil {
		raw, err = json.Marshal(string(raw))
	}
	if err != nil {
		return 0, fmt.Errorf("measure tool result: %w", err)
	}
	return len(raw), nil
}

func captureIDs(list []tickets.Attachment) []int64 {
	ids := make([]int64, len(list))
	for i, a := range list {
		ids[i] = a.ID
	}
	return ids
}

type getCaptureIn struct {
	Demande string `json:"demande" jsonschema:"Identifiant numérique de la demande, ou sa référence sous la forme CPP-0042."`
	Capture int64  `json:"capture" jsonschema:"Identifiant de la capture, pris dans un champ « captures » de comite_get_ticket."`
}

type captureJSON struct {
	Demande int64 `json:"demande" jsonschema:"Identifiant numérique de la demande."`
	Capture int64 `json:"capture" jsonschema:"Identifiant de la capture, dont l'image accompagne ce résultat."`

	jpeg []byte
}

func (c captureJSON) image() *mcp.ImageContent {
	return &mcp.ImageContent{Data: c.jpeg, MIMEType: "image/jpeg"}
}

func (c toolCall) getCapture(ctx context.Context, in getCaptureIn) (captureJSON, error) {
	ok, err := c.s.limiter.allow(ctx, "capture:"+c.caller, mcpCaptureLimit, time.Hour)
	if err != nil {
		return captureJSON{}, err
	}
	if !ok {
		return captureJSON{}, refusalError(strconv.Itoa(mcpCaptureLimit) + " captures par heure au plus pour cette connexion : réessaie plus tard")
	}
	id, err := c.ticketID(ctx, in.Demande)
	var data []byte
	if err == nil {
		data, _, err = c.s.tickets.Capture(ctx, id, in.Capture)
	}
	switch {
	case errors.Is(err, tickets.ErrNotFound):
		return captureJSON{}, refusalError("aucune capture ne porte cet identifiant dans cette demande : comite_get_ticket liste les siennes")
	case errors.Is(err, tickets.ErrStorage): // tickets.Store.Capture already logged it
		return captureJSON{}, refusalError("capture indisponible : le stockage ne répond pas, réessaie plus tard")
	case err != nil:
		return captureJSON{}, err
	}
	if data, err = images.ForModel(data); errors.Is(err, images.ErrTooManyPixels) { // stored before the limit on a side
		return captureJSON{}, refusalError("capture illisible : ses dimensions dépassent la limite")
	}
	if err != nil {
		return captureJSON{}, fmt.Errorf("shrink capture: %w", err)
	}
	return captureJSON{Demande: id, Capture: in.Capture, jpeg: data}, nil
}

type ticketStatsIn struct {
	Du string `json:"du,omitempty" jsonschema:"Premier mois, au format AAAA-MM. Sans valeur : onze mois avant au."`
	Au string `json:"au,omitempty" jsonschema:"Dernier mois, inclus, au format AAAA-MM. Sans valeur : le mois en cours."`
}

type statusCountJSON struct {
	Statut        string `json:"statut"         jsonschema:"todo, in_progress, waiting ou done."`
	StatutLibelle string `json:"statut_libelle" jsonschema:"À traiter, En cours, En attente de l'adhérent ou Fait."`
	Nombre        int    `json:"nombre"         jsonschema:"Demandes en place dans ce statut aujourd'hui."`
}

type monthStatJSON struct {
	Mois             string  `json:"mois"                          jsonschema:"Mois, au format AAAA-MM (heure de Paris)."`
	Categorie        string  `json:"categorie"                     jsonschema:"Identifiant de la catégorie."`
	CategorieLibelle string  `json:"categorie_libelle"             jsonschema:"Nom de la catégorie."`
	Deposees         int     `json:"deposees"                      jsonschema:"Demandes déposées ce mois et encore en place."`
	Closes           int     `json:"closes"                        jsonschema:"Demandes closes ce mois, supprimées ou purgées depuis comprises."`
	HeuresMoyennes   float64 `json:"heures_moyennes_de_traitement" jsonschema:"Délai moyen, en heures, du dépôt à la clôture des demandes closes ce mois ; 0 quand aucune ne l'a été."`
	Evitees          int     `json:"evitees"                       jsonschema:"Demandes qu'une fiche d'aide a résolues avant l'envoi, ce mois."`
}

type monthRangeJSON struct {
	Du string `json:"du" jsonschema:"Premier mois lu, AAAA-MM."`
	Au string `json:"au" jsonschema:"Dernier mois lu, inclus, AAAA-MM."`
}

type ticketStatsResult struct {
	Periode monthRangeJSON    `json:"periode"           jsonschema:"Mois que couvre « par_mois »."`
	EnPlace []statusCountJSON `json:"demandes_en_place" jsonschema:"Demandes présentes aujourd'hui par statut, quelle que soit la période."`
	ParMois []monthStatJSON   `json:"par_mois"          jsonschema:"Une ligne par mois et par catégorie où il s'est passé quelque chose, dans l'ordre des mois."`
	Note    string            `json:"note"              jsonschema:"Ce que les chiffres comptent et ne comptent pas."`
}

func (c toolCall) ticketStats(ctx context.Context, in ticketStatsIn) (ticketStatsResult, error) {
	s := c.s
	month := func(raw string, def time.Time) (time.Time, error) {
		if raw == "" {
			return def, nil
		}
		return time.ParseInLocation(tickets.MonthLayout, raw, s.paris)
	}
	refused := refusalError("du et au : format AAAA-MM, du avant au")
	to, err := month(in.Au, s.now().In(s.paris))
	if err != nil {
		return ticketStatsResult{}, refused
	}
	from, err := month(in.Du, time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, s.paris).AddDate(0, 1-statsMonths, 0))
	if err != nil {
		return ticketStatsResult{}, refused
	}
	du, au := from.Format(tickets.MonthLayout), to.Format(tickets.MonthLayout)
	if du > au {
		return ticketStatsResult{}, refused
	}
	stats, err := s.tickets.Stats(ctx)
	if err != nil {
		return ticketStatsResult{}, err
	}
	out := ticketStatsResult{Periode: monthRangeJSON{Du: du, Au: au}, EnPlace: make([]statusCountJSON, 0, len(ticketStatuses)), ParMois: []monthStatJSON{},
		Note: "« deposees » ne compte que les demandes encore en place : une demande close puis supprimée, ou purgée " +
			plural(s.cfg.RetentionDays, "jour", "jours") + " après sa clôture, ne compte plus que dans « closes ». " +
			"« evitees » compte les demandes qu'une fiche d'aide a résolues avant l'envoi."}
	for _, st := range ticketStatuses {
		out.EnPlace = append(out.EnPlace, statusCountJSON{Statut: string(st), StatutLibelle: st.Label(), Nombre: stats.ByStatus[st]})
	}
	for _, m := range stats.Months {
		if m.Month < du || m.Month > au {
			continue
		}
		j := monthStatJSON{Mois: m.Month, Categorie: m.Category, CategorieLibelle: s.tickets.Catalog.CategoryLabel(m.Category),
			Deposees: m.Submitted, Closes: m.Closed, Evitees: m.Avoided}
		if m.Closed > 0 {
			j.HeuresMoyennes = float64(m.HoursToClose*10/int64(m.Closed)) / 10 // one decimal
		}
		out.ParMois = append(out.ParMois, j)
	}
	return out, nil
}
