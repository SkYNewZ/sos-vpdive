# 0003. Serve the committee's workflows as an MCP skill (Skills over MCP, beta)

| Field    | Value |
|----------|-------|
| Date     | 2026-12-12 |
| Status   | Accepted, amended by [ADR 0004](0004-share-the-club-rules-between-both-assistants.md): the skill also carries the club's rules and the pricing fiche |
| Deciders | Owner |
| Branch   | `feature/mcp-consent-and-skill` |

## Context

The MCP server's `Instructions` explain the data model in a few paragraphs: where
the data comes from, how to find a person, the formats. How the tools chain to
handle a request is left to the client's model. MCP has a beta extension for
that, « Skills over MCP » (`io.modelcontextprotocol/skills`, SEP-2640). A server
serves `skill://<name>/SKILL.md` through `resources/read` and answers
`skills/list` and `skills/get`. The Copilote VPdive has served one since its
ADR 0012. In December 2026 ChatGPT imports such skills, but not every client
does.

go-sdk v1.9.0 has no skills helper. It does offer `AddResource`,
`AddReceivingCustomMethod` and `ServerCapabilities.AddExtension`.

## Decision

- **One skill, `sos-vpdive-comite`.** `internal/web/SKILL.md` is embedded in the
  binary and served to every connection. It is in French, like the
  `Instructions`.
- **Contract, the Copilote's.** The capabilities declare `resources` and the
  extension, without `directoryRead`. `skills/list` and `skills/get` answer the
  skill with its frontmatter and a manifest (SHA-256 digest and size, computed at
  start). They carry `resultType: "complete"`, a `ttlMs` of 5 minutes and
  `cacheScope: "public"`, since the file holds no member data. An unknown URI
  answers `-32602`. A broken frontmatter stops the start.
- **No new tool, no fiche.** The skill describes the existing `comite_*` tools.
  `TestMCPSkillNamesOnlyExistingTools` checks that it names every tool and no
  other. Fiches and the KB stay out, as they do from every tool.

## Alternatives considered

- **A longer `Instructions` text.** Every client reads it, but it is sent on each
  connection and is meant to stay short.
- **A skill kept in the repository only.** Assistants connected to production
  would never see it.

## Consequences

- **Positive:** clients that load skills get the workflows step by step, next to
  the tools.
- **Negative:**
  - The extension is beta: its contract may change, and the code has to follow
    it by hand.
  - The skill must stay aligned with the tools; the test enforces the names, not
    the meaning.
- **Neutral:**
  - Clients without the extension ignore it.
  - The server now sets its capabilities itself, so it no longer advertises
    `logging`, which it never used.
