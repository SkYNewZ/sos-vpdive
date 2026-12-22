# sos-vpdive

A small help desk for a volunteer-run diving club whose members use VPDive.
Members ask for help through a public form, and a few committee members
answer. One Go binary serves two sites: one for members, one for the
committee.

- Members need no account. Before sending, the form shows the help fiches
  that may already answer them, and each request gets a private tracking link.
- The committee works from a live board: status, assignee, internal notes,
  history, and the requester's VPDive payments next to each request.
- New requests reach the committee by mail, and optionally by Web Push or
  Pushover. Both sites install as phone apps.
- The service never connects to VPDive. The committee imports VPDive's Excel
  exports by hand, or a script pushes them.

## Try it locally

You need Go (version in `go.mod`), `make` and `curl`.

```sh
cp .env.example .env
# In .env: APP_ENV=development, BASE_URL=http://sos.localhost:8080,
# ADMIN_BASE_URL=http://comite.localhost:8080, SECRET_KEY=$(openssl rand -base64 32),
# OWNER_USERNAME=alice, and empty TURNSTILE_* and S3_* values.
make account ARGS='-name Alice -role Présidente alice'   # prints a temporary password
make run
```

Sign in at http://comite.localhost:8080 with that password: the first sign-in
asks for a new one. Then import the members list on the Imports page. The
members site is http://sos.localhost:8080. Without `S3_*`, screenshots are
stored under `DATA_DIR/captures`.

`make test`, `make lint` and `make css` run the tests, the linter and the
stylesheet build.

## Deploy

```sh
docker build --build-arg VERSION=$(git describe --tags --always) -t sos-vpdive:local .
cp .env.example .env                                    # fill in every required value
docker compose up -d --wait
docker compose exec app /sos-vpdive reset-password -name "First name" -role "Function" <OWNER_USERNAME>
```

`.env.example` lists every variable with a comment. The service refuses to
start when a required one is missing or invalid, and names it.

The image is distroless and runs as a non-root user on a read-only file
system. The database lives in the `/data` volume, next to the photos the
committee members choose on « Mon compte » (`/data/avatars`, encrypted). The owner
(`OWNER_USERNAME`) creates the other committee accounts on the « Comptes »
page, each with a temporary password to change at the first sign-in. If the
owner loses their password, this prints a new temporary one:

```sh
docker compose exec app /sos-vpdive reset-password <OWNER_USERNAME>
```

The image has no shell, so `exec` runs the binary itself.

### Reverse proxy

- Terminate TLS and forward both host names to port 8080 with the `Host`
  header unchanged.
- Set `X-Forwarded-For` and list the proxy's address, as the container sees
  it, in `TRUSTED_PROXIES`. For a proxy on the same host as the example
  compose file, the default `172.30.30.1/32` (the gateway of the network
  pinned in `compose.yaml`) is right.
- Never log the path or the `Referer` header of members-site requests.
  Tracking links carry a secret token, and a tracking page sends its own
  address as `Referer` with every file and form it loads. nginx's default
  `combined` log format records both.
- Do not buffer `/evenements` on the committee site, and keep the read
  timeout above 60 seconds (nginx: `proxy_buffering off; proxy_read_timeout 1h;`).
  It is a live stream with a keepalive every 25 seconds. Without it, the board
  still works but needs a manual refresh.
- Do not buffer `/assistant/messages` either, and keep the read timeout above
  150 seconds (nginx: `proxy_buffering off; proxy_read_timeout 180s;`). The
  model can stay silent for over 60 seconds; otherwise answers stop mid-way.
- Accept request bodies up to 16 MB on both sites (nginx:
  `client_max_body_size 16m;`). A request can carry three 5 MB screenshots.
- Serve HTTP/2. Every open committee tab holds a live stream, and HTTP/1.1
  allows only six connections per host name.
- The example compose file publishes the port on 127.0.0.1 only. For a proxy
  on another machine, change the binding and firewall the port.
- You can restrict the committee site, by IP address for example. A script
  that pushes exports must then connect from an allowed address, and the
  proxy must pass its `Authorization` header through. The same goes for the
  assistants that members connect to the MCP server.

## Adapt it to your club

What is specific to a club lives in versioned files. They are embedded in the
binary and checked at startup.

| File | Holds |
| --- | --- |
| `config/categories.yaml` | Form categories, their extra fields and help texts. A `committee_only` category never shows on the form. |
| `config/products.yaml` | The choices of a field with `options_from: products` |
| `config/vpdive.yaml` | Links to VPDive pages, shown to the committee |
| `config/robots.yaml` | AI crawlers that get a 403 |
| `config/calendar.yaml` | Labels of the calendar's categories, activities, places and roles as the import script pushes them, and a tint (1 to 5) per category. A value missing here shows as received. |
| `kb/*.md` | The help fiches (next section) |

Once ids are in use, keep them. A request keeps the ids it was filed with,
and the committee sees « retiré » next to a value that no longer exists.

App icons are PNG files in `internal/web/static/icons/membres/` and
`comite/`: 192 and 512 px, a 512 px maskable one with the logo inside the
central 80 % circle, a 180 px Apple icon and a 32 px favicon. The app names
are in `internal/web/pwa.go` and `templates/layout.html`. The members' icons
add the [SOS icon by Freepik from Flaticon](https://www.flaticon.com/free-icons/sos)
to the club logo, and its free licence asks for this credit.

Chrome's install dialog shows the screenshots in
`internal/web/static/screenshots/membres/` and `comite/`: `etroite.png`
(824 × 1830) and `large.png` (1280 × 800). A test checks those sizes. Take
them on a local instance filled with the synthetic files of
`testdata/fixtures/`, never with real requests.

### Fiches

Each recurring problem gets a fiche in `kb/<id>.md`, with an answer for the
member and a procedure for the committee:

```markdown
---
id: carnet-plongee-annulee
titre: Une plongée annulée a été décomptée de mon carnet
index: Sortie annulée par le club mais plongée encore débitée du carnet.
categories: [carnet, remboursement]
liens_vpdive: [paiements]
---

## Réponse adhérent

Short text shown to the member before sending.

## Procédure résolveur

1. Numbered steps in VPDive.
```

`categories` takes ids from `config/categories.yaml`, and `liens_vpdive`
takes keys from `config/vpdive.yaml`. The text supports paragraphs, `- `
lists and `1. ` lists. The repository is public, so a fiche never quotes a
price, a member's name or a secret: link the club's price page instead.

A fiche ships with the binary, so changing one means a commit and a deploy.
`go run ./cmd/sos-vpdive validate-kb` runs the startup checks and lists the
`[À COMPLÉTER : …]` marks still to fill in. CI runs it too, and a malformed
fiche stops the service from starting.

## VPDive exports

The committee imports four exports on the Imports page. Each upload shows a
preview for 15 minutes, and confirming replaces what the previous import
stored.

| Export | Where in VPDive | Used for |
| --- | --- | --- |
| Members list | « Liste des membres », « Télécharger » | Who may use the form |
| Payments | Payments page, « Télécharger Excel », with the filters the Imports page gives | Payments on each request, « Annulations », « À vérifier » |
| VPayDive | VPayDive page, « Exporter (Excel) », over the « Du » and « Au » dates | « Encaissements Mollie » on each request, « À vérifier » |
| Membership campaign | The campaign's follow-up page (`/f/campaign/users/<token>`), « Télécharger » | Who paid the membership and the licence, and whose file is validated |

The service reads only the columns it needs. It hashes the names on payment
lines, keeps their comments sealed with the rest of the line, and never reads
addresses or civility. Of the campaign export it reads the status, names,
validation, membership, licence and settlement columns only: never the age,
section, medical certificate, licence number or documents.
`MEMBERS_MAX_AGE`, `PAYMENTS_MAX_AGE`, `VPAYDIVE_MAX_AGE`, `CAMPAIGN_MAX_AGE`,
`CALENDAR_MAX_AGE` and `CARNETS_MAX_AGE` set when the committee is reminded to
import again. Payment and Mollie lines, campaign people and carnet cards are
deleted after 90 days without a new import, the members list after 12 months. Calendar events are deleted 12
months after their start.

### Pushed imports

A script can push the exports on a schedule instead. The script lives
outside this repository: it signs in to VPDive, the service never does. Set
`IMPORT_TOKEN` (32 characters or more, `openssl rand -base64 32`) to turn the
route on. Without it, the route answers 404.

```sh
curl --fail-with-body -X POST -H "Authorization: Bearer $IMPORT_TOKEN" \
  --data-binary @export.xlsx https://comite.example.org/api/imports/payments
```

The type is `members`, `payments`, `vpaydive` or `campaign`. The body is the `.xlsx` file
exactly as VPDive produced it. The file goes through the checks of an upload,
without the preview, and the journal names « script » as its author. A file
holding less than half of the data in place is refused: upload it by hand if
it is right.

The type `calendar` takes the club's activity calendar as JSON, which only
the script produces: there is no manual upload. Each event is stored or
updated by its id; a stored event that starts within the pushed window and is
missing from the push is deleted, and older events stay as history. A
calendar holding less than half of the events stored in its window is
refused. A malformed calendar is refused with `invalid_calendar`.

The type `carnets` takes the carnet carts of VPDive's payments page as JSON,
which only the script produces: there is no manual upload either. Each push
replaces every card. A card goes to the member whose last and first names
match its holder; a card that matches no member, or two, is left out and
counted in `to_check`. A push holding less than half of the cards in place
is refused, and a malformed one with `invalid_carnets`.

The answer is JSON: `{"result": "imported", "read": 120, "kept": 118,
"skipped": 2, "to_check": 3}`, with `"unchanged"` when the file has the same
bytes as the latest import of its type. A refusal reads
`{"error": "<code>", "message": "…"}`:

| Status | Code |
| --- | --- |
| 400 | `interrupted`: the body was cut short |
| 401 | `unauthorized`: wrong token, logged without the token |
| 404 | `unknown_type` |
| 413 | `too_large`: body over 5 MB |
| 422 | The file is refused: `too_large` (over 50 MB once decompressed), `too_many_rows`, `invalid_workbook`, `no_header`, `missing_column`, `invalid_number`, `invalid_date`, `empty_product`, `duplicate_email`, `invalid_email`, `invalid_calendar`, `invalid_carnets` or `too_few` |
| 429 | `rate_limited`: 10 calls an hour per address |
| 500 | `internal` |

A refusal the service journaled (413, 422, 500) also carries
`"recorded": true`.

Each refused file (413 or 422) sends a mail to the club inbox. When an
import outlives its maximum age, the club inbox gets one mail as well: with a
script, it means the script has stopped working.

Every run goes to a journal the imports page shows under each export: the
five latest runs with their outcome, and a chart of the last 30 days (the
rows of each day's last successful push, a mark on the days a run failed).
A run the script could not complete is reported to
`POST /api/imports/{type}/failure` with the same token, as JSON:
`{"code": "vpdive_failed", "detail": "bridge: HTTP 403"}`. The code matches
`^[a-z][a-z0-9_]{0,63}$`; the known ones read in French on the page
(`sign_in_capped`, `vpdive_session`, `vpdive_failed`, `push_failed`,
`push_refused`), any other shows its detail, cut to 200 characters. The
answer is `{"result": "recorded"}`; a malformed report, or a body over 4 KiB,
gets 400 `invalid_failure`, and the route has its own counter of 10 calls an
hour per address. A reported failure sends no mail. Runs are deleted after 90 days.

The script should download the members list without a filter and the two
payment exports over the last 24 months, push each file unchanged, keep no
copy, and push nothing when a download fails.

## Optional services

An invalid Umami or Sentry setting turns that tool off with a warning at
startup, and the service starts anyway.

### Fiche and category suggestions

With `SUGGEST_API_KEY` set, one OpenAI Decisions call selects a fiche and suggests
a category independently. Either decision can abstain.
The model receives only each fiche's `id` and manually written `index`, plus
the request's category, extra fields and description. Article bodies and
resolver procedures are not sent. Public category IDs, labels and field labels
are also sent as choices. `SUGGEST_BASE_URL` defaults to
`https://api.openai.com`, and `SUGGEST_MODEL` to `gpt-6-luna`. An explicit
`autre` choice means no article fits. A refusal or invalid answer discards only
that decision; the other valid decision is retained. A transport or document
error loses both decisions. Only known ids can select an article. A confidence below `0.80` yields no
article. This conservative cutoff comes from a small real-ticket pilot; it
needs recalibration on a larger labeled corpus.

Category suggestions require confidence of at least `0.90`, a provisional,
uncalibrated cutoff. The current category produces no suggestion; `autre` is a
valid category and `__none__` means abstention. Committee-only categories are not
choices. Advice is encrypted and appears only on open committee ticket pages.
The committee can apply it, keep the current category, or reclassify manually.
Manual classification and closing permanently resolve the suggestion, including
when a model answer arrives late or the request reopens. Opening a page never
recalculates advice, and historical requests are not backfilled.

The combined call uses the existing `SUGGEST_*` settings and counts once toward
its quota and usage journal. A partially invalid answer is journaled as
`invalid_output` while its valid decision is retained. Token cost and latency
may increase with the extra question; one call does not mean an unchanged cost.
The `suggest-bench` output includes `category` and `category_confidence` alongside
the existing article result; it never calls the summarizer.

Each fiche must have a unique, nonempty `index` of at most 120 Unicode
characters. Duplicate ids or indexes and the reserved id `autre` refuse
startup. Write the symptom that distinguishes the article from its neighbors,
not its full answer. The choices are built from the loaded KB for each call.
The KB is embedded: changed files take effect after rebuilding and restarting.

`SUMMARY_API_KEY` independently enables a short committee summary through a
Messages API provider. `SUMMARY_BASE_URL` defaults to
`https://api.anthropic.com` and `SUMMARY_MODEL` to `claude-haiku-5-5`.
Providers such as DeepSeek can use their Messages-compatible endpoint instead.
Summary calls turn reasoning off and accept at most 400 output tokens.
Historical summaries are kept, including when summary generation is disabled.

Both services receive the description as typed, unmasked; the requester's
identity fields and screenshots are not sent. Members only read the fiche's
written answer. A generated summary is shown to the committee only.
The calls run in parallel, each with its own `*_TIMEOUT` (8 s) and
`*_DAILY_LIMIT` (200 per Paris day). Either service works when the other is
disabled, capped or fails. A request can always be submitted without either.
The form usage journal records each actual call's model, tokens, duration and
cost, never the request text. `SUGGEST_PRICE_INPUT` and `SUGGEST_PRICE_OUTPUT`
default to `0.10` and `0` dollars per million tokens; summary costs need both
`SUMMARY_PRICE_INPUT` and `SUMMARY_PRICE_OUTPUT`.

**Configuration migration:** `LLM_*` is no longer read. Move the previous
Messages provider settings to `SUMMARY_*`, and configure `SUGGEST_*` with an
OpenAI key separately. Leaving both keys empty disables both services.
The assistant retains its separate `ASSISTANT_*` settings.

`suggest-bench -messages DIR -out DIR [-runs N]` tests only the Decisions
selector. Each `message*` file is a JSON object with `category`, `values` and
`description`, matching the form. Results include the selected fiche,
confidence, tokens and duration; summary generation is never called.
Use independently reviewed expected choices when measuring accuracy: past
suggestions are observations, not validated labels. A confidence cutoff needs
representative labeled cases, including requests with no matching article.

### Committee assistant

Off by default: set `ASSISTANT_ENABLED=true`, with `ASSISTANT_API_KEY`. It adds
an « Assistant » page to the committee site and an « Analyser » button on each
request. A resolver pastes a member's message or asks a question, and the model
answers from the club's data through read-only tools: the members list, VPDive
and Mollie payments, the carnet cards and their history, the calendar, the membership campaign, the requests filed in the tool, cancelled
outings and the fiches. It changes nothing. The resolver acts in VPDive.

Answers can display monthly activity charts, status tiles and expandable
tables through validated server-rendered blocks. Request pages use the same
visuals, with the full imported evidence available below each summary.
Charts count known registrations, not completed dives. Invalid assistant
blocks fall back to escaped text; no frontend dependency or extra script is
needed. Animations respect the reader's reduced-motion preference.

The model provider receives the resolver's text, the request being analysed
(with its requester's name, seasons and licence end) and what the tools
return: member and participant names, seasons and licence end, payment lines and their comments, carnet cards with each debit and its author,
outings and carts, summaries of past requests and the fiches. For the
membership campaign of a person, it receives the file status, when and by
whom it was validated, and each membership and licence entry with its state,
method and date; `find_member` also returns campaign people the members list
does not name yet. One answer reads the payments, outings, requests and
memberships of three people at most. An outing it opens
lists every participant with their registration, role and cart (payment status
and amount), and the names of those who unregistered, with the author of each
unregistration. In all of it, email addresses, phone numbers and bank
details (IBAN or French RIB) are masked by pattern before leaving. Screenshots
and internal notes are never sent.

Conversations are encrypted in SQLite and private to the signed-in account,
including from the owner. The Assistant page restores the latest chat and lists
recent ones; « Nouvelle conversation » opens an empty chat. History remains
readable for 7 days from creation, including after logout or a server restart.
A chat can be continued for 30 minutes after its last successful answer, for no
more than 2 hours from creation, 20 questions or 256 KiB of provider context.
After that, its composer is replaced by a read-only notice and an
« Ouvrir une nouvelle conversation » button; no old context is copied.
Logout and password revocation cancel live answers. An erasure or a content
deletion (request, message or capture, including ticket retention) removes all
accounts' conversations in the same database transaction. The daily purge removes
seven-day archives; reads enforce that limit even before the purge runs.

When `SUMMARY_API_KEY` is configured, one background `SUMMARY_*` call generates
a short title from the masked first question. It never delays the answer and is
counted in the usage journal with SUMMARY prices. Without that provider, or after
a failed title attempt, a dated fallback title stays available; reading or
continuing the chat never retries the title call. Each account gets
`ASSISTANT_DAILY_QUESTIONS` questions a day (50 by default). The owner sees a
usage journal at `/assistant/journal`: what the assistant and the suggestions
cost per day over 30 days, per month over 12 and per account this month, then
the last 100 questions with their tokens but not their text. Costs are
estimates from `ASSISTANT_PRICE_*`, `SUGGEST_PRICE_*` and `SUMMARY_PRICE_*`; a chart counts calls
instead unless every call it shows has a price.
The assistant has its own provider, apart from the suggestions':
`ASSISTANT_BASE_URL` (Anthropic by default), `ASSISTANT_API_KEY` and
`ASSISTANT_MODEL`. Claude Sonnet 5.5 at effort `high` gave the best answers in
our tests
([ADR 0002](docs/adr/0002-run-the-assistant-on-sonnet-and-suggestions-on-haiku.md)).

![Model benchmark of 2026-10-09: scores, mean and longest durations, cost per answer or call](docs/adr/0002-benchmark.svg)

Reasoning is on by default and streams its summary while the model thinks;
`ASSISTANT_THINKING=false` turns it off.
`ASSISTANT_EFFORT` (`low` to `max`) sets how much the model reasons and
writes. `ASSISTANT_MAX_TOKENS` caps each model call, reasoning included:
32 000 tokens by default, 8 000 without reasoning. The journal's cost counts
cache writes at 1.25 times the input price.
When an answer hits the cap, the resolver sees what it wrote, with a note that
it was cut. The provider must support tool use through the Messages API.

### MCP server

Off by default: set `MCP_ENABLED=true`. Committee members can then connect
Claude or ChatGPT to the committee site and question the club's data in their
own words: read a request with its thread, report on last month, chart the
requests by category. The server only reads. It has no tool that changes
anything and it runs none of the app's own model features; the member's
assistant works on what the tools return.

#### Connect Claude or ChatGPT

1. Sign in to the committee site, open « Mon compte », then « Voir mes
   connexions », and copy the connector address. It is the committee site's
   address followed by `/mcp`.
2. In Claude, open « Personnaliser », then « Connecteurs », choose « Ajouter »
   and « Ajouter un connecteur personnalisé », and paste the address. In
   ChatGPT, open « Plugins », choose « Ajouter » and « Ajouter un serveur MCP
   personnalisé », paste the same address and leave the authentication on
   OAuth.
3. The application opens the committee site in your browser. Sign in if it
   asks, read what the application will be able to read, and choose
   « Autoriser ».
4. Ask something. « Quelles demandes sont encore ouvertes, et depuis quand ? »
   is a good first question.

![Adding the connector in Claude, the consent screen of the committee site, then an answer with a chart drawn from test data](docs/mcp-connecteur.gif)

To take an application's access away, go back to « Connexions » and choose
« Retirer l'accès ». Changing your password ends all your connections too.

![The sign-in, step by step: the application gets a 401, reads the OAuth metadata, sends the member to the consent screen, exchanges its code for tokens, then calls the tools](docs/mcp-flux.svg)

#### What the tools read

| Area | Tools |
| --- | --- |
| Requests | The list with its filters, one request with its messages, internal notes and journal, its screenshots, and monthly figures by category |
| Members | Search, payments (VPDive, Mollie and carnet cards), outings, membership campaign, FFESSM licence |
| Club | The calendar and one outing with its participants, cancelled outings still to settle, the membership follow-up, payments to check, the state of each import |

The two licence tools exist only with the club's FFESSM account configured.
Every tool and every field carries a description, so the assistant needs no
other documentation.

#### What leaves the server

What a tool returns goes to the provider of the member's assistant, under the
member's own Claude or ChatGPT account. Names, amounts, the text of requests,
internal notes and email addresses are sent as they are. Phone numbers and
bank details (IBAN or French RIB) are masked by pattern in text. A screenshot
is sent when the assistant opens it, one at a time, and nothing in the picture
is masked. Fiches and the summaries written by the app's own models are never
sent. A connection made before screenshots were added cannot open them until
its owner connects the application again. Asked about one person, a name that
several people bear returns no payments, outings or membership. The lists
(membership follow-up, payments to check, an outing's participants) show that
person's row with a homonym flag, as the committee pages do.

#### Operation

- `MCP_CLIENT_HOSTS` lists the hosts an application may publish its OAuth
  client document on, `claude.ai,chatgpt.com` by default. The app fetches these
  documents over HTTPS, from those hosts only: let it reach them. To let Hermes
  Agent connect, add `nousresearch.github.io`.
- The server also offers a skill, `skill://sos-vpdive-comite/SKILL.md`, which
  walks an assistant through the committee's workflows. Applications that
  support MCP skills load it on their own; the others ignore it.
- Applications call `/mcp`, `/oauth/token` and `/.well-known/oauth-*` from
  their own servers, with no session. The proxy must pass their
  `Authorization` header through. If you restrict the committee site by
  address, let the applications' servers in; Anthropic publishes its range.
- An access token lasts one hour. A connection ends 30 days after its last
  use, when its owner revokes it, or when the account's password changes.
- A connection makes 600 calls an hour at most, opens 60 screenshots, and makes
  30 lookups in the federation's register.
- Logs and traces name the tool that was called, never what it was asked or
  what it returned.

### Mail

Mail goes out through the SMTP relay of `SMTP_*`, always encrypted:
`SMTP_TLS=implicit` (port 465) or `SMTP_TLS=starttls` (port 587). Resend
works as is (host `smtp.resend.com`, user `resend`, the API key as
password). Check the SPF and DKIM records of `MAIL_FROM`'s domain before
going live.

Mails wait in a database queue and are retried for 7 days, so a relay outage
loses nothing. A mail that fails for good shows on the committee's
« Envois » page, where it can be sent again.

### Committee alerts

An alert reads « CPP-0042 · Léa Martin · Carnet, solde de plongées », followed
by the model's summary when there is one. Web Push alerts are encrypted for
the device, so Apple's and Google's servers cannot read them. Pushover gets
them in clear, like the club mailbox. An alert is sent once; if that fails,
the mail still arrives.

- Pushover: set `PUSHOVER_APP_TOKEN` to the token of an application created
  on pushover.net. Each resolver who wants alerts sets their user key on the
  « Notifications » page.
- Web Push: run `sos-vpdive vapid-keys` once and copy both keys into `.env`.
  Keep them, because new keys end every subscription. Set `VAPID_SUBJECT` to
  the club's bare address, `mailto:club@example.org`: the service refuses
  `mailto:<club@example.org>`, which Apple answers with a 403.
- Each resolver turns alerts on device by device on the « Notifications »
  page, which also sends a test notification. On iPhone this only works from
  the installed app, on iOS 16.4 or later.

### Screenshot storage

Production keeps screenshots in an S3-compatible bucket, such as Cloudflare
R2. Create the bucket in the EU jurisdiction (endpoint
`https://<account>.eu.r2.cloudflarestorage.com`, `S3_REGION=auto`), keep it
private and limit the API token to object read and write on that bucket.
Give the service a bucket of its own: a daily job deletes any object it does
not recognise once it is 24 hours old. Screenshots are encrypted before
upload, and only the service serves them.

### Usage and errors

Umami counts page views once `UMAMI_SCRIPT_URL` and a website ID per site are
set (`UMAMI_WEBSITE_ID` for members, `UMAMI_ADMIN_WEBSITE_ID` for the
committee). Host Umami on another origin than both sites: on the same origin,
the browser would hand it tracking tokens in `Referer`, so the service
ignores such a script URL. Pages are reported by route (`/suivi/[masqué]`), Umami
sets no cookie, and a browser with Do Not Track on never loads the script.

Sentry receives the server's errors, logs and traces when `SENTRY_DSN` is set
and `APP_ENV` is not `development`. Every error-level log line becomes an
issue, while expected refusals such as invalid input or rate limits do not.
Request data and the user are removed before an event leaves.

Langfuse records the LLM calls when `LANGFUSE_ENABLED=true` and both
`LANGFUSE_PUBLIC_KEY` and `LANGFUSE_SECRET_KEY` are set. Use an Application key
of the project. The public key is the project id Langfuse shows, without a
`pk-lf-` prefix. `LANGFUSE_BASE_URL` defaults to the EU cloud,
`https://cloud.langfuse.com`. Each committee question becomes a trace named
`assistant` that holds its model calls and tool reads. Each request filed
becomes a trace named `ticket-suggest` that holds the fiche selection and the
summary. Traces contain the prompts, tool results and answers with every email
address, phone number, IBAN and RIB masked. Names, amounts and outings stay
readable. Sentry and any other OTLP collector get the same spans without this
content. The environment comes from `SENTRY_ENVIRONMENT`, so local test traces
can be filtered out from production. A missing key or a non-https URL turns
Langfuse off with a warning. To stop it, set `LANGFUSE_ENABLED=false` and
redeploy.

## Before going live

On a real Android phone and a real iPhone:

1. Install both apps. Each opens on its own page, without the browser bar.
2. Turn alerts on in the committee app, then file a request from the members
   app. The phone shows « Nouvelle demande » with the reference, the
   requester and the category, and a tap opens the request.
3. Refuse the permission on another device: the « Notifications » page says
   how to allow it.
4. Turn alerts off, then on again, then sign out: the device stops receiving
   them.

## Data protection

- Personal data is encrypted with AES-256-GCM before it reaches SQLite or the
  bucket. The keys derive from `SECRET_KEY`.
- The service checks at startup that `SECRET_KEY` decrypts the existing data,
  and refuses to start otherwise. There is no key rotation: with another key,
  the data is lost. Back the key up apart from the database.
- Logs and traces never hold a token, an email address, a name or a request's
  text.
- Suggestions send the model provider a request's category, extra fields and
  description as typed, unmasked, and never the requester's name, email address
  or screenshots. The committee assistant sends the resolver's text, the request
  it analyses and its tool results with email addresses, phone numbers and bank
  details (IBAN or French RIB) masked by pattern, plus the names and data it
  reads; screenshots and internal notes are never sent (see « Committee
  assistant »).
- With the MCP server on, what its tools return goes to the provider of each
  member's own assistant: internal notes and email addresses included, phone
  numbers and bank details masked in text, screenshots unmasked when the
  assistant opens one (see « MCP server »).
- Erasing a person on the « Effacement » page deletes their requests, their
  member entry and every payment, Mollie line, carnet card, calendar
  participation and unregistration under their name, a namesake's included.
  Where they unregistered someone else from an outing, or wrote a line of
  someone else's card, their name is removed from that record. The next
  imports bring back what VPDive still holds.

## Backup and restore

`backup` makes a consistent copy of the database with SQLite's backup API. The
copy stays encrypted and does not hold the key. Screenshots are not in it:
they stay in the bucket. Account photos are not in it either: copy
`/data/avatars` with the database, or the accounts go back to their drawn
avatar.

```sh
docker compose exec app /sos-vpdive backup /data/backup-$(date +%F).db
docker compose cp app:/data/backup-$(date +%F).db .
```

To restore on a blank machine, bring the same `.env` (same `SECRET_KEY`), then:

```sh
docker compose stop app      # skip on a blank machine
docker compose run --rm -v "$PWD/backup-2026-10-05.db:/restore/backup.db:ro" app restore /restore/backup.db
docker compose up -d --wait
```

`restore` refuses a backup that `SECRET_KEY` cannot decrypt. Keep backups for
30 days. They pile up in the volume: remove old ones with
`docker run --rm -v <project>_data:/data busybox rm /data/backup-2026-09-05.db`,
or write them to a mounted host directory.

## Continuous integration

Every push to `main` or `develop` and every pull request runs gofmt,
`go vet`, golangci-lint, the tests with the race detector, `validate-kb`, an
image build, and a guard that fails on committed spreadsheets, CSV files,
databases or `.env` files (synthetic workbooks in `testdata/fixtures/` are
allowed). Once those pass, a push to `develop` publishes
`skynewz/sos-vpdive:latest` on Docker Hub, and a `vX.Y.Z` tag publishes
`skynewz/sos-vpdive:X.Y.Z`. A fork changes `IMAGE` and the login user in
`.github/workflows/ci.yml` and sets its own `DOCKERHUB_TOKEN` secret.

## License

MIT
