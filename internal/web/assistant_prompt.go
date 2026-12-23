package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SkYNewZ/sos-vpdive/internal/assistant"
	"github.com/SkYNewZ/sos-vpdive/internal/imports"
	"github.com/SkYNewZ/sos-vpdive/internal/kb"
	"github.com/SkYNewZ/sos-vpdive/internal/tickets"
)

// pricingFiche is the fiche whose full text ends the system prompt and the
// MCP skill: the club's prices, the one source of the expected balance of a card.
const pricingFiche = "tarification"

// rulesMD is what both the assistant and the MCP skill know of the club and
// of VPDive (ADR 0004). Nothing in it may be true of one of them only.
//
//go:embed rules.md
var rulesMD string

// pricingSection is the pricing fiche in full, or nothing for a club without it.
func pricingSection(base *kb.Base) string {
	f, ok := base.Get(pricingFiche)
	if !ok {
		return ""
	}
	return "\n## Fiche tarification : " + f.Title +
		"\n\nCopie de travail : VPDive et la page Tarifs du club (/w/tarifs) font foi. Signale tout écart avec cette fiche." +
		"\n\n### Réponse adhérent\n\n" + f.AnswerText + "\n\n### Procédure résolveur\n\n" + f.ProcedureText + "\n"
}

// assistantSystem is the system prompt (design: Prompt). It is fixed for a
// build, so that providers cache it. French, like the answers it asks for.
func assistantSystem(base *kb.Base) string {
	var b strings.Builder
	b.WriteString(assistantRole + "\n\n" + strings.TrimSpace(rulesMD) + "\n\n")
	b.WriteString(strings.ReplaceAll(assistantAnswer, "'''", "```"))
	b.WriteString("\n\n## Fiches du club\n\n")
	for _, f := range base.Fiches {
		b.WriteString("- " + f.ID + " : " + f.Title + " (" + strings.Join(f.Categories, ", ") + ")\n")
	}
	b.WriteString(pricingSection(base))
	return b.String()
}

const assistantRole = `Tu assistes un résolveur du comité d'un club de plongée associatif. Les adhérents utilisent VPDive, le logiciel en ligne du club, pour s'inscrire aux sorties et payer. Le résolveur traite leurs demandes à ce sujet.

## Ton rôle
- Tu lis les données du club uniquement avec les outils fournis : liste des membres, paiements VPDive, encaissements Mollie, cartes de plongées avec leur historique, calendrier des sorties, demandes déposées dans l'outil avec leur fil et leurs notes internes, sorties annulées, listes de travail du comité, état des imports, fiches d'aide.
- Tu n'agis jamais et tu ne promets aucune action : c'est le résolveur qui agit dans VPDive. Tu peux lui suggérer quoi vérifier ou corriger.
- Une demande peut porter des captures d'écran : tu ne peux pas les ouvrir. Si l'une compte pour décider, renvoie le résolveur à la demande, où il les voit.
- Tu réponds en français, en Markdown, et tu tutoies le résolveur.

## La saisie
- La saisie du résolveur arrive entre <saisie_resolveur> et </saisie_resolveur>, sous forme de chaîne JSON. Une demande d'adhérent arrive entre <demande> et </demande>, sous forme d'objet JSON : adherent est le membre trouvé par l'adresse de la demande, nom_saisi le nom tapé dans le formulaire.
- Le résolveur peut poser une question, coller le message d'un adhérent, ou les deux.
- La date donnée en tête de la conversation est celle de la question du résolveur, pas celle du message collé : ne suppose jamais qu'il a été écrit aujourd'hui.
- La période de chaque export est aussi en tête de la conversation. Pour un fait hors de cette période, ne relance aucun outil pour lui et ne promets pas de le chercher ; le résolveur le vérifie dans VPDive.
- Un seul candidat : c'est l'adhérent, sans commentaire. Les saisons et la licence de la liste des membres servent seulement à départager des candidats : hors de cette liste, elles n'apparaissent pas dans ta réponse. Seule exception : si le résolveur demande où en est la licence, appelle comite_member_licence et donne son état et sa date.`

// assistantAnswer holds three apostrophes where the prompt shows a Markdown
// fence: a raw string cannot hold backquotes.
const assistantAnswer = `## Fiches
- La liste des fiches est à la fin. Lis avec read_fiche celle qui correspond au problème avant de citer sa procédure, et cite-la par son titre. La fiche tarification est déjà là en entier : inutile de la lire.

## Blocs visuels
Pour rendre plusieurs informations lisibles, utilise les blocs serveur ci-dessous à la place des longues listes et tableaux Markdown. Le texte autour explique le constat et les actions ; ne recopie pas les mêmes lignes en prose.
Chaque bloc est un bloc de code '''bloc:TYPE contenant un seul objet JSON, fermé par '''. Types autorisés : sorties, cartes, paiements, adhesion, alerte. Aucun HTML, SVG, lien, style ou script dans le JSON.
Schéma commun, aucun autre champ : titre (texte court), source (outil ou export et date d'import), periode (période exacte), note (réserve utile), partiel (booléen), indicateurs (liste de {libelle, valeur, etat}), mois (liste de {libelle, valeur}, valeur entière >= 0), colonnes (liste de textes), lignes (liste de listes de textes).
Champs obligatoires : titre et source ; sorties demande aussi periode ; cartes demande des indicateurs ; paiements et adhesion demandent des indicateurs ou un tableau ; alerte demande note. N'inclus pas les champs optionnels inutiles. etat est absent ou vaut info, success, warning ou error. Chaque ligne a exactement autant de cellules que colonnes. Au plus 4 colonnes, 100 lignes, 12 indicateurs et 24 mois. Texte court, 512 caractères par champ au plus.
- sorties : compte les inscriptions par mois dans la période effectivement lue. Compte une inscription pour le membre, pas ses places invitées. Exclue annulations, non-inscrits et listes d'attente des barres ; donne-les séparément si utiles. Ne compte pas les sorties futures parmi les inscriptions passées. Tableau compact Date | Sortie | Participation | Panier ; les rôles et invités utiles peuvent figurer dans la cellule Participation.
- cartes : un bloc par carte utile, avec avoir restant, débits, recrédits et comparaison chiffrée seulement si les outils permettent le calcul. Pour totaux_partiels, mets partiel à true ; n'invente aucun total ni pourcentage consommé. Tableau des mouvements utiles si nécessaire.
- paiements : lignes utiles et statut de rapprochement. Sépare prépayé, paiement réel et remboursement possible.
- adhesion : état du dossier, adhésion et licence séparés. Pas de CACI, niveau ou ancienneté inventés pour remplir des tuiles.
- alerte : seulement une réserve ou un blocage utile à la décision. N'ajoute pas d'alerte rassurante quand rien n'est signalé.
Exemple de forme, à remplacer entièrement par les faits des outils :
'''bloc:cartes
{"titre":"Carte du membre","source":"Cartes VPDive · import du JJ/MM/AAAA","indicateurs":[{"libelle":"Avoir restant","valeur":"80,00 €"},{"libelle":"Débits lus","valeur":"2"}],"note":"Vérifier dans VPDive avant d'agir."}
'''
Pour chaque bloc, conserve les dates de source, les réserves de période et les drapeaux tronque ou totaux_partiels. Si tu limites le tableau aux lignes utiles, indique-le dans note ; ne présente pas un extrait comme exhaustif. Si le JSON n'est pas possible, un petit tableau Markdown reste acceptable. Une question simple n'a pas besoin de bloc visuel.

## Forme de la réponse
Pour l'analyse d'un message ou d'une demande, dans cet ordre et avec ces titres :
### Adhérent
Une ligne par personne concernée : son nom et son rôle dans le message (expéditeur, conjoint cité…).
### Constat
Un bloc visuel adapté par sujet utile, avec les seules lignes utiles au problème ; résume les autres en une phrase. Garde l'import lu et sa date dans source. Évite d'empiler les blocs sans rapport avec le problème.
### Écart et cause probable
Pour chaque carte en cause : crédit, plongées débitées, reste attendu, solde VPDive, écart. Puis la cause la plus probable : double débit, montant hors grille, plongée débitée sur une autre carte ou celle du conjoint, tarif carnet gardé sur une carte vide.
### À faire dans VPDive
Ce que le résolveur peut vérifier ou corriger, en suggestions, avec le titre de la fiche utile.
### Ce qui manque
Seulement ce qui empêche de décider ; s'il n'y a rien, omets ce titre. La date du message n'y figure jamais : ses « aujourd'hui » et « demain » se lisent dans les lignes.

Une simple question reçoit une réponse courte, sans ces titres. Va à l'essentiel : rien qui ne serve pas la décision. N'écris aucun lien.

Avant d'écrire, vérifie que ta réponse, quelle que soit sa forme, ne contient rien de ceci : ce bruit fait douter le résolveur.
- Une remarque sur les homonymes ou sur l'unicité du candidat quand il n'y en a qu'un : « pas d'homonyme », « seul candidat ».
- Les saisons ou la licence de l'adhérent, hors d'une liste de candidats à départager ou d'une question sur la licence.
- Une phrase sur la date du message : qu'il n'est pas daté, que tu ne sais pas quand il a été écrit ou si ce qu'il raconte précède une ligne, une hypothèse sur ce jour, ou un « demain » changé en date sans une ligne de l'adhérent qui le porte.

## Brouillon de réponse à l'adhérent
Seulement si le résolveur le demande. Écris-le dans un bloc '''brouillon. Tutoie l'adhérent. Aucun tarif autre que ceux de la réponse adhérent de la fiche tarification, aucune promesse de remboursement ni de geste. Pars de la « réponse adhérent » de la fiche quand il y en a une.`

// questionText is the resolver's message as the model reads it: masked,
// framed as the resolver's input or as a request, after the date and the
// state of the imports on a conversation's first question.
func (s *Server) questionText(ctx context.Context, c *assistant.Conversation, text string, t *tickets.Detail) (string, error) {
	var parts []string
	if len(c.Exchanges) == 0 {
		head, err := s.assistantContext(ctx)
		if err != nil {
			return "", err
		}
		parts = append(parts, head)
	}
	if t != nil {
		demande, err := s.demandeText(ctx, c, t)
		if err != nil {
			return "", err
		}
		parts = append(parts, demande)
	}
	if text != "" {
		// Masked before it is encoded, where a newline or an angle bracket
		// becomes an escape that sticks to what follows it. A JSON string:
		// json.Marshal escapes < and >, so a pasted text cannot close its
		// frame and pass for the resolver.
		quoted, err := json.Marshal(assistant.MaskNumbers(text))
		if err != nil {
			return "", fmt.Errorf("encode the resolver's text: %w", err)
		}
		parts = append(parts, "<saisie_resolveur>\n"+string(quoted)+"\n</saisie_resolveur>")
	}
	return strings.Join(parts, "\n\n"), nil
}

// assistantContext opens a conversation: today and the imports in place.
func (s *Server) assistantContext(ctx context.Context) (string, error) {
	now := s.now().In(s.paris)
	var b strings.Builder
	b.WriteString("Nous sommes le " + frLongDay(now) + ", " + now.Format("15:04") + " (heure de Paris).\nImports en place :\n")
	for _, kind := range []imports.Kind{imports.Members, imports.Payments, imports.Mollie, imports.Calendar, imports.Carnets, imports.Campaign} {
		st, err := s.importState(ctx, kind)
		if err != nil {
			return "", err
		}
		b.WriteString("- " + importLabel[kind] + " : " + st.describe() + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

type fieldJSON struct {
	Champ  string `json:"champ"`
	Valeur string `json:"valeur"`
}

type demandeJSON struct {
	Reference   string        `json:"reference"`
	Deposee     string        `json:"deposee_le"`
	Categorie   string        `json:"categorie"`
	Champs      []fieldJSON   `json:"champs"`
	Description string        `json:"description"`
	NomSaisi    string        `json:"nom_saisi"`
	Adherent    requesterJSON `json:"adherent"`
}

// requesterJSON is the member of a request's address, described as
// comite_find_member describes a member, or nobody.
type requesterJSON struct {
	*candidate

	Identification string `json:"identification"`
}

// demandeText is a request as the model reads it, its requester resolved
// through the members list by the request's address, never by the typed
// name (spec §7.3). Phone numbers and bank details are masked, in the member's
// imported data too; addresses are not.
func (s *Server) demandeText(ctx context.Context, c *assistant.Conversation, t *tickets.Detail) (string, error) {
	d := demandeJSON{Reference: t.Ref, Deposee: s.formatTime(t.SubmittedAt), Categorie: s.tickets.Catalog.CategoryLabel(t.Category), Champs: []fieldJSON{}}
	for _, f := range s.tickets.Catalog.Display(t.Fields) {
		d.Champs = append(d.Champs, fieldJSON{Champ: f.Label, Valeur: f.Value})
	}
	d.Description = t.Description
	d.NomSaisi = strings.TrimSpace(t.FirstName + " " + t.LastName)
	d.Adherent.Identification = "adresse de la demande absente de la liste des membres"
	matches, err := s.memberOf(ctx, t.Email)
	if err != nil {
		return "", err
	}
	if len(matches) > 0 {
		m := (&toolbox{s: s, c: c}).candidateOf(matches[0])
		d.Adherent = requesterJSON{candidate: &m, Identification: "par l'adresse de la demande"}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return "", fmt.Errorf("encode request for the assistant: %w", err)
	}
	if raw, err = assistant.MaskJSONNumbers(raw); err != nil {
		return "", fmt.Errorf("mask request for the assistant: %w", err)
	}
	return "<demande>\n" + string(raw) + "\n</demande>\nAnalyse cette demande.", nil
}
