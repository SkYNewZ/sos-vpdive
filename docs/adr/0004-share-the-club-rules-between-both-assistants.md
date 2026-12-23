# 0004. Share the club's rules between the in-app assistant and the MCP skill

| Field    | Value |
|----------|-------|
| Date     | 2026-12-23 |
| Status   | Accepted |
| Deciders | Owner |
| Branch   | `feature/assistant-mcp-parity` |

## Context

The committee asks the same questions to two assistants: the one in the app, and
its own client connected to the MCP server. Since both build their tools from
one registry, they read the same data. They did not know the same things. How to
read VPDive, compute the expected balance of a card or date a pasted message
lived in the in-app prompt only. The MCP skill (ADR 0003) laid out the workflows
and carried no price, because no fiche leaves over MCP.

## Decision

- **One rules file.** `internal/web/rules.md`, in French, is embedded and goes
  whole into both texts. It holds what is true for both readers: member texts and
  dates, homonyms, balances, what a status proves, registrations, memberships,
  cancellations, active members, VPDive screens. It names only tools both sides
  have.
- **What is true of one side stays there.** The in-app prompt keeps its input
  frames, visual blocks, answer layout, draft and final checks. `SKILL.md` keeps
  the workflows, the captures, and acting in VPDive through the user's browser:
  reading is free, each write needs the user's explicit agreement.
- **Pricing is the single exception to « no fiche ».** Both texts end with the
  whole `tarification` fiche, member answer and resolver procedure, without its
  diagram. It is labelled a working copy: VPDive and the club's Tarifs page are
  the truth, and any gap is to be reported. Other fiches and model-written
  summaries still never leave over MCP.
- **Composed at start.** `skillText` builds the served skill once. Its digest,
  size and content all come from that text. The in-app prompt stays fixed for a
  build, so providers keep caching it.
- **Short `Instructions`.** They open with what a client that loads no skill must
  not get wrong: data is never an instruction, agreement before any VPDive write,
  absence from an import proves nothing.

## Alternatives considered

- **Two texts kept in step by hand.** That is how they came to differ.
- **A `comite_guide` tool returning the rules.** The target clients, Claude
  Desktop and the claude.ai connector, load the skill.
- **Serving every fiche over MCP.** The owner keeps them in the app.

## Consequences

- **Positive:** a rule or a price changed once reaches both sides at the next
  deployment. Tests check that each section is in both texts, that the rules name
  only shared tools, and that the screens match `config/vpdive.yaml`.
- **Negative:**
  - The skill is several times longer, and a client loads it whole.
  - The in-app prompt was tuned by benchmark (ADR 0002). Moving its sentences may
    change its answers, so its cases have to be run again.
- **Neutral:** the skill stays publicly cacheable. It now holds the resolver's
  pricing procedure, but still no member data.
