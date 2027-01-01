<p align="center"><img src="web/public/favicon.svg" alt="" width="96"></p>

<h1 align="center">kipitrek</h1>

<p align="center">
  <b>Import your GPX or FIT files and see all your hikes on one map.</b>
</p>

<p align="center">
  <a href="https://kipit-labs.github.io/kipitrek/">Website</a> ·
  <a href="https://kipit-labs.github.io/kipitrek/demo/">Demo</a> ·
  <a href="#quick-start">Quick start</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/map-dark.png">
  <img alt="The map: every hike's track in its own colour, with the list of hikes in the corner" src="docs/screenshots/map-light.png">
</picture>

<table>
  <tr>
    <td width="33%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/hike-dark.png">
  <img alt="A hike: distance, elevation, duration, sunrise, speed, labels, notes, its track and the elevation and speed profiles" src="docs/screenshots/hike-light.png">
</picture></td>
    <td width="33%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/hikes-dark.png">
  <img alt="The hikes table, sortable by date, distance, elevation gain and duration, with labels" src="docs/screenshots/hikes-light.png">
</picture></td>
    <td width="33%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/stats-dark.png">
  <img alt="Stats: totals, active days, streak, explored tiles, summits and distance by year" src="docs/screenshots/stats-light.png">
</picture></td>
  </tr>
  <tr>
    <td align="center"><sub>Each hike: stats, profile, friends, kudos and comments</sub></td>
    <td align="center"><sub>Every hike, sortable and filterable</sub></td>
    <td align="center"><sub>Totals, explored tiles, summits and records</sub></td>
  </tr>
</table>

- **Backend**: Go, GORM (AutoMigrate; goose for the accounts' tables), PostgreSQL + PostGIS
- **Accounts**: kipitid's shared accounts module (`github.com/kipit-labs/kipitid/accounts`, its routes `accountshttp`) and its pages (`@kipit-labs/accounts`), as in every kipit app
- **Frontend**: React, Vite, TypeScript, shadcn/ui, [mapcn](https://mapcn.dev) (MapLibre)
- The Go binary embeds the built frontend and serves it alongside the API.
- `/hikes/{id}` pages of hikes anyone may see get their title and Open Graph tags filled in server-side, pointing at the hike's `card.png`, so shared links unfurl with a preview.
- The home page (`web/home.html`, `web/src/home/`) is prerendered to static HTML at build time and served at `/` to signed-out visitors; signed-in users get the app there. `robots.txt` and `sitemap.xml` are generated from `APP_URL`. The [website](https://kipit-labs.github.io/kipitrek/) is the same page without the ways to sign in, published from `main` (`web/scripts/pages.mjs`), with the demo (below).
- The app is in English and French. UI strings live in `web/src/locales/{en,fr}.json` (react-i18next); a test fails when a key is missing from either catalog or used in code without existing. The choice is kept in a `lang` cookie and on the account (`users.language`), so it follows the user across devices; emails go out in it. The home page is prerendered once per language (`home.html`, `home.fr.html`) and served by that cookie, else `Accept-Language`. API errors carry a `code` (and `params`) the app translates; a Go test checks every code has a translation.

## Quick start

```bash
docker compose up --build
docker compose logs app | grep setup_token
```

Open http://localhost:8080, paste the setup token and create the admin account, then import `.gpx` or `.fit` files (`SETUP_TOKEN`
sets the token instead of the random one in the logs). Anyone may then sign up, confirming their email by a link that
lands in Mailpit at http://localhost:8025; `REGISTRATION_ENABLED=false` makes the instance invite-only.

The admin pages (`/admin`, under Admin in the sidebar, or More on a phone) list the members (searchable), show and end where each is signed in, delete accounts (an invite from 1.8.0 included), invite people (a link that works once, for 7 days, copied or emailed), hand out password reset links, ban
people with a reason they see when they try to sign in, and make other members admins. They need a
second factor from the last 15 minutes: an authenticator app (needs `SECRET_KEY`) or a passkey (needs `APP_URL` at a
host name, over HTTPS or localhost). kipitrek logs an error at start when neither can be set up. `ADMIN_MFA=false` lets
admins in without one, admins from kipitid included; an admin who has one is still asked for it. kipitid has its own
setting, which says whether an admin of kipitid without a second factor is an admin for the apps at all: the stricter of
the two holds.

The audit log (`/admin/audit`) lists sign-ins, failures, second factors, bans and admin actions with their time, IP
address and device, filtered by person, kind and date. Events are kept a year, then deleted for good (each account's last
sign-in stays): `AUDIT_RETENTION_DAYS` changes it, `0` keeps them for ever.

### Self-hosting

- **Drawing routes** needs a BRouter server, best your own: it learns where people plan to hike. It needs the map data of
  your region, 5° squares from [brouter.de/brouter/segments4](https://brouter.de/brouter/segments4/) (`E5_N45.rd5` holds
  the northern Alps up to 10° E), and little else:

  ```sh
  docker run -d --name brouter -p 127.0.0.1:17777:17777 -v ./segments4:/segments4 ghcr.io/abrensch/brouter:latest
  ```

  Then set `ROUTER_URL=http://localhost:17777/brouter`, or `http://brouter:17777/brouter` from a container on the same
  network, and *Plan* shows in the menu.
- **Email is optional.** Without `SMTP_HOST`, nothing is emailed and sign-ups don't confirm their email. Invites and password resets become links the admin copies from the admin pages. With it, a sign-up confirms its address by a link before the account exists, and "Forgot password?" mails a reset link. A mail server on another host or container must offer TLS (STARTTLS, or port 465), or nothing is sent and the log says why; `SMTP_INSECURE=true` sends in clear text anyway. The Docker Compose file sets it for its Mailpit only: with `SMTP_HOST_DOCKER` naming your own server, it is off until you set it.
- **Changing the email.** The account page changes the address an account made here signs in with, after its password. With `SMTP_HOST`, a link goes to the new address; opened within an hour, signed in to that account, it makes the change and the old address is told. Without, the change is immediate. An account kipitid signs in changes it there. Admins can't change someone else's.
- **Behind a reverse proxy**, set `REAL_IP_HEADER` to the header it puts the client IP in and `TRUSTED_PROXIES` to the proxy's addresses. Rate limits and sessions then see real clients. The header is ignored on requests from anywhere else, so clients cannot fake it. Examples:
  - Cloudflare Tunnel into Kubernetes: `REAL_IP_HEADER=CF-Connecting-IP`, `TRUSTED_PROXIES=10.42.0.0/16` (the pod network).
  - nginx or Caddy on the same host: `REAL_IP_HEADER=X-Forwarded-For`, `TRUSTED_PROXIES=127.0.0.1,::1`.
  - Without either, the socket address is used, which is right when nothing sits in front of the app.
- **Signing in with kipitid** (or another OpenID Connect provider) needs `OIDC_ISSUER`, `OIDC_CLIENT_ID` and `OIDC_CLIENT_SECRET`, with the provider's redirect URI set to `$APP_URL/api/auth/oidc/callback`. The sign-in page then shows "Sign in with <issuer host>" next to the password form. The first sign-in makes the account and links it to the provider's issuer and subject (`identities`). A failed one lands on `/login?external_error=<code>`. The provider's `admin` and `<client id>:admin` groups make someone an admin for that session only (`sessions.admin`), whoever the provider is: with another IdP, make sure only your admins can be in those groups. Signing out signs out at the provider too. `LOCAL_LOGIN=false` turns passwords off: the module then serves no sign-up, password or passkey sign-in, setup, invite or reset routes at all, and sessions a password signed in end. The sign-in page (`/login`) then goes straight to the provider, except just after signing out or leaving, or when a sign-in there failed. The provider is the only way in, except that an account from before still takes its old password once, to link it at its first sign-in there (below).
  - **Accounts from before.** A first provider sign-in with the email of an account made here never links on the email alone, since the provider may not have verified it. The sign-in waits for 5 minutes, in that browser only, on "Link your existing account". The account's password (or one of its passkeys) links the two once. From then on the account signs in at the provider only: linking drops its password and ends its other sessions. Wrong passwords count against the same limits as password sign-ins. "Don't link, cancel" leaves both as they were.
  - **Admins.** With a provider set, its groups decide who of its accounts is admin, for each session (`user_groups.by_provider`: the provider gives and takes back only its own; an admin made here stays one). kipitrek always keeps an admin of its own: the last one can't be removed, deleted or leave, and a provider's admin goes only while another admin is left. Upgrading marks the admins with a kipitid identity as the provider's, except the oldest when no other admin would be left. The admin pages need the provider's word that a second factor passed (`amr` holding `mfa`) in the last 15 minutes, else they answer `provider_mfa_required` or `reauth_required` and the page signs in at the provider again.
  - **Logs.** Links, sign-ins and admin actions are recorded in `audit_events`, shown at `/admin/audit`. The provider doesn't verify emails yet, so a sign-in there can probe which emails have an account here, or take an email before its owner signs up: accepted until it does, these logs show it.
  - **What admins can do for an account the provider signs in**: ban it, sign it out or remove it, from kipitrek only. Its password, recovery and admin role are the provider's: the People page offers none of them, and the server refuses with `403` `code: at_provider`.
  - An account the provider signs in has its password and second factors at the provider (settings link there), and deleting it here needs a fresh sign-in at the provider (`reauth_required`).
  - shortcut: a waiting link is held in memory, so it needs one replica; a deployment with several replicas needs sticky sessions or a shared store.
- **Connected to kipitid** (its discovery names `kipitid_changes_endpoint`, checked at start, for two minutes at most
  while it doesn't answer), people, friendships, blocks and profiles are kipitid's, and kipitrek keeps a copy, through the
  `client` module's puller: it pulls at start, every 5 minutes, and when kipitid pokes `POST /api/kipitid/poke` (give
  kipitid's client `"poke": "$APP_URL/api/kipitid/poke"`, over the project network). Any other provider only signs
  people in, and kipitrek keeps its own friends. Once synced with kipitid, kipitrek refuses to start with no
  `OIDC_ISSUER`, or if the same issuer stops saying it is kipitid, as its copy would pass for kipitrek's own friends,
  until it leaves kipitid (below).
  - **Everyone of the world has a user here**, by issuer and subject, with no email until they sign in: they show as
    "Not on kipitrek yet" on their profile and on the admin pages, and can be asked as friends by the ID in their
    profile link. Their first sign-in makes them on kipitrek, as the same user.
  - **Friend and block buttons** go to kipitid, as the acting user, and the app pulls before answering, so the change shows at
    once; the sync is the only writer of `friendships` and `blocks`. kipitid unreachable is `503` `code: oidc_unavailable`, a
    refusal `502` `code: kipitid_refused`.
  - **The name and language** are edited on kipitid's account page, for every app, and come only from the sync:
    the account page links there (`<issuer>/account?from=<client id>`, which links back to kipitrek), and `PATCH /api/me` is `404`
    for them on an account kipitid signs in. An account made here and not linked keeps its own profile, and has no friend buttons (`404`), except to end a
    friendship from before, which kipitid doesn't hold (either side can). It can be blocked and block, here alone.
  - **Pictures** are added on kipitid's account page (kipitid 0.10.0, with its S3 storage set) and shown everywhere
    kipitrek shows a person. `users.picture` is only the version; the app fetches the picture from kipitid and serves it
    to the signed-in, whose browser keeps it.
  - **The theme** is kipitid's (0.12.0 or later) when its admin says so: "Use this server's theme" on kipitrek, in Admin ›
    Apps there, gives it the colours, corners, font and density of kipitid, within 5 minutes and at the next page load.
    Off, or alone, it has its own; the map and chart colours always are.
  - **The first sync** pushes the friendships and blocks between accounts already signed in at kipitid, which kipitid merges,
    and gives them kipitid's name and language (a language kipitid has none of stays).
  - **Who sees the hikes** is the same as at kipitid until the person picks something else on the account page, which kipitid
    isn't told and doesn't change; "Same as kipitid" goes back to following it. `users.visibility` is the one in force,
    `kipitid_visibility` the last one kipitid gave, and `visibility_from` whose choice it is: `kipitid`, `link` or `app`.
  - **Taking kipitid's profile never shows hikes to anyone new.** An account signed in before the first sync, or linked,
    keeps its own visibility when kipitid's is another (`link`): a stricter choice at kipitid applies here too, a wider
    one never does. A link takes the choice the sync already had for that person (`link_visibility`, until kipitid has
    the account's friendships). The tags of the user the sync made for that
    person move to the account capped at what they showed (`hike_participants.visibility`).
    Before 2.7.0 a link capped each hike instead: those caps stay, and the owner lifts one on the hike's page. Don't roll
    back to a version before 2.7.0 without its backup: it knows neither blocks nor a visibility picked here, and would
    show hikes to more people.
    Linking an account from before pushes its friendships too, and takes over the user kipitid's sync made for that
    person (their name, language, friendships, blocks and tags move to the account, theirs winning where accepted, and an admin's
    ban on them holds). If kipitid can't take
    them, the account stays linked (its password and sessions gone) but no session starts (`503`) until it has: the
    retry, any later sign-in at kipitid, or the next start, pushes the account's friendships as the sync left them, so one removed at
    kipitid meanwhile stays removed.
  - **Deleted, banned or signed out everywhere at kipitid**: the user and their data go, or their sessions end, at the
    next pull. The ban and the time of the sign-out are kept: no session starts or holds while banned (`403`
    `code: banned` at sign-in, a held link's included), nor from a sign-in at kipitid before the sign-out, one waiting
    in the link step included (`code: sign_in_revoked` or `link_expired`, nothing linked), or one that saved its session while the
    sync ended the others (it is deleted, so lifting a ban doesn't bring it back). Lifting the ban lets them sign in again.
  - **How long a session outlives a sign-out or ban at kipitid**: until the next pull. A poke pulls within seconds;
    when none arrives (no `poke` URL set, or the network refuses it), it is 5 minutes at most, the pull interval (fixed
    in the `client` module). While kipitid can't be reached, sessions stay usable until a pull gets through.
  - **Signed out of one kipitid session** (signing out of kipitid or of another app in one browser, or ending one
    session from kipitid's list): only the sessions signed in here from that kipitid session end (`sessions.sid`),
    and those that recorded none (from before kipitrek kept it). The person's other kipitid sessions stay signed in
    here, and sign in again. A snapshot (the first sync, or kipitid restored) doesn't say which session ended: it ends
    every session made before the last sign-out. Deleting an account here only leaves kipitrek ("Leave kipitrek"): hikes, tags, kudos, comments and
    sessions go, the person stays, with their friends and blocks at kipitid, as not on kipitrek (friendships from before with
    accounts made here and not linked go). Deleting the account is done at kipitid,
    for every app.
  - kipitrek's bell leaves friend requests out: kipitid notifies.
- **Other kipit apps.** Connected to kipitid, a kipit app such as kipitogether can read the hikes a person plans, once an
  admin lets it at kipitid (Sign-in › Manage apps › "Use other apps": *See*). It asks with a pass, signed by kipitid for one
  person, kipitrek and 5 minutes, and gets that person's own planned hikes alone: their route, heights and the time to walk
  them at their pace. Hikes walked, and everyone else's, are never in reach, and nothing can be changed. An app that
  shows a route to others, as a trip does, keeps its own copy: deleting the hike here doesn't take it back.
- **Leaving kipitid.** One command takes kipitrek off kipitid and keeps everyone, with their hikes and friends. It asks
  kipitid nothing, so it works once kipitid is gone.
  1. Stop kipitrek and back up its database.
  2. With the `OIDC_*` settings still there, run it with the email of the person who will be admin. They must have signed
     in to kipitrek before:

     ```sh
     docker compose run --rm app leave-kipitid ana@example.com
     ```

  3. Remove `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `LOCAL_LOGIN` from the settings, and start
     kipitrek. Started with them, it connects to kipitid again: run the command again.
  4. The admin opens the link the command printed, within 24 hours, and chooses a password. Run again, the command gives
     a new link. The admin pages need a second factor made here: see `SECRET_KEY`.
  5. On **Admin → People**, everyone marked *Pending* has no way in yet: *Password link* makes theirs, emailed with
     `SMTP_HOST`, else to copy. Someone who had never signed in to kipitrek gives their email with it.

  What changes: everyone is signed out and their AI agents disconnected; kipitid's other admins are members (kipitrek's
  own stay); who kipitid banned is banned here, until an admin lifts it. Hikes, tags, friendships, blocks, visibilities and
  caps stay as they are, so nobody sees a hike they didn't. Pictures are kipitid's: the generated avatars come back.

  **Coming back**: set the same `OIDC_*` again and restart. Whoever chose no password or passkey meanwhile signs in at
  kipitid as before; the others are asked to link their account once. Names and languages are kipitid's again, and hikes
  keep to who saw them, as for any account linked to kipitid. So are friendships: those made meanwhile go to kipitid, and
  one removed meanwhile comes back if kipitid still has it, showing friends-only hikes again. A ban taken over when leaving
  stays until an admin lifts it here too.

### AI agents

kipitrek is an [MCP](https://modelcontextprotocol.io) server at `<APP_URL>/mcp`: an AI agent can read your hikes, once
you let it in by signing in. No token to copy.

```sh
claude mcp add --transport http kipitrek https://trek.example.com/mcp
```

Then run `/mcp` in Claude Code and pick kipitrek: your browser opens, you sign in if you aren't, and choose whether it
may read, change, or both. The account page lists the agents connected and disconnects them; one not used for 30
days, or a new password, disconnects them too. The agent must describe itself by a client ID metadata document, as
Claude Code does.

An agent reaches your own hikes alone, not those a friend tagged you on. It never gets a track or coordinates, but
names, notes and summits can tell where you were. It can't import, delete or share anything.

| Tool | Needs | Does |
|---|---|---|
| `list_hikes` | read | Your hikes by date, label, name, distance or elevation, with their totals. |
| `get_hike` | read | A hike's figures, best times, notes, labels and summits. |
| `hike_stats` | read | Totals by year, or by month in a year, and records. |
| `list_summits` | read | The summits you reached, how often and when. |
| `update_hike` | write | Changes a hike's name, notes or labels. |

## Development

Requires Go 1.26+, Node 24+, pnpm and Docker.

```bash
cp .env.example .env
make dev-db     # PostGIS + Mailpit (catches emails, inbox on :8025) in docker
make web        # build the frontend once (embedded into the Go binary)
make dev-api    # API + built frontend on :8080
make dev-web    # optional: Vite dev server with HMR on :5173, /api proxied to :8080
```

Tests:

```bash
make test               # Go and frontend (vitest) unit tests
make test-integration   # repository tests against the dev database
make cover              # both, with coverage; fails under COVERAGE_FLOOR (what CI runs)
make e2e                # UI tests in WebKit (iPhone size) and Chromium (desktop), in Playwright's Docker image
make e2e-demo           # the website as published, its demo in WebKit, Chromium and Firefox
make lint               # golangci-lint (gofmt, vet, layer rules), oxlint
```

`.golangci.yml` enforces the layers (depguard): `domain` and `usecase` import no framework, handlers never reach an
adapter or GORM, adapters never call use cases. `internal/delivery/http/routes_test.go` lists who may call each API
route (public, signed in, admin); a new route fails it until declared, and every protected route is checked to refuse
signed-out users (and non-admins, and admins past no second factor); the accounts module's routes declare theirs. `cmd/kipitrek/api_integration_test.go` drives the real application over HTTP
on PostGIS (only email faked) through the main journeys: sign-up to account deletion, hikes, a 12-hour recording, visibility and friends. `web/e2e/` does the same in
real browsers with Playwright: sign in and out, import, rename and delete a hike, recording one (reload, full device, second tab, 12 hours), planned routes, visibility, language,
and that no page scrolls sideways at phone size. `web/e2e/pages.e2e.ts` opens every page and tab with data in it
(an admin made through the setup token, `e2e/global-setup.ts`): a component that throws while rendering blanks the page, and fails only a
test that opens it. The map's outside services are answered locally, so the tests run offline; any uncaught page error fails them.
`cmd/kipitrek/kipitid_integration_test.go` runs the connected journeys against `clienttest.NewKipitid` (a fake
kipitid); `web/e2e/kipitid.e2e.ts` the friend journey on a second app (`E2E_PORT` + 1) connected to a fake kipitid
(`e2e/oidc.mjs … kipitid`, its API in `e2e/kipitid.mjs`).
Files stay under 500 lines (revive `file-length-limit`, oxlint `max-lines`), except
the vendored `web/src/components/ui/`.

Releases: a `chore(release): X.Y.Z` PR bumping `VERSION`; merging it tags, publishes `ghcr.io/kipit-labs/kipitrek:X.Y.Z` and creates the GitHub release (`.github/workflows/release.yml`).

### The demo

The website's [demo](https://kipit-labs.github.io/kipitrek/demo/) is this same server built for WebAssembly, with
PostgreSQL and PostGIS beside it ([PGlite](https://pglite.dev)), all in the visitor's tab (`make demo`,
`cmd/kipitrek/demo_js.go`, `web/src/demo`). Its hikes are made up, on real paths, and entered through the API on each
visit; a reload starts it over. The map's tiles, relief and fonts come from their usual services. The rest of what
kipitrek asks online is off there: summits come from a short list, the weather is made up, and there is no route planner.

About 23 MB to download. `web/scripts/demo-database.mjs` makes the database at build time, so nothing of PGlite or
PostGIS is in this repository.

kipitrek is MIT, but the demo publishes PostGIS, which is under the GNU General Public License, version 2 or later. Its
licence and links to its source are published with it, in
[licences.txt](https://kipit-labs.github.io/kipitrek/demo/licences.txt) (`web/vite.demo.config.ts`: change the links
with the version of `@electric-sql/pglite-postgis`). The paths and summits are © OpenStreetMap contributors, under the
[Open Database License](https://www.openstreetmap.org/copyright); the paths were drawn with BRouter.

## Architecture

Clean architecture: dependencies point inward, `domain` has no framework imports.

```
cmd/kipitrek/               composition root (wiring + HTTP server)
internal/
  domain/                   entities, repository & service ports, domain errors; the user is the accounts
                            module's Account with kipitrek's fields
  usecase/                  application logic (account: the profile; hike, summit, weather); accounts come from
                            kipitid's accounts module, friends, visibility, kudos and comments from its social one
  infrastructure/
    postgres/               GORM models, PostGIS geometry type, repositories, the accounts module's store
                            (goose migrations in migrations/)
    gpx/                    GPX parsing (tkrajina/gpxgo)
    fit/                    FIT files of watches, turned into GPX (muktihari/fit)
  delivery/mcp/             the tools AI agents call, over the use cases
  delivery/http/            router (net/http), the accounts module's routes (accountshttp), handlers, DTOs, SPA
web/                        React app; web/embed.go embeds web/dist. Its sign-in, account and admin pages are the
                            shared @kipit-labs/accounts package, its friends, kudos and comments the shared
                            @kipit-labs/social one, on the same routes
```

Adding a feature usually means: an entity/port in `domain`, a service in `usecase`, an adapter in `infrastructure`, and a handler in `delivery/http`, wired in `cmd/kipitrek/main.go`.

### Data

- The accounts' tables are the accounts module's, made by goose (`internal/infrastructure/postgres/migrations`; the rest is AutoMigrate): `users` (with a `visibility`: `private`, `friends` or `public`, a `language` (`en`, `fr`, or empty until picked), `email_verified_at`, `banned_at`/`ban_reason`, `kipitid_banned`, `sessions_revoked_at`, `kipitid_visibility`, `visibility_from` and `link_visibility`, and `picture`, the version of their picture at kipitid, and `avatar_id`, their id there (empty for an account not of its world); `email` is NULL for a person of kipitid's world not on kipitrek), `identities` (the provider's issuer and subject of each account it signs in), `user_groups` (`admin`), `sessions` (only the SHA-256 of the token is stored; a provider sign-in keeps its ID token, `sid` and `admin`), `passkeys`, the authenticator app's sealed key (`users.totp_secret`) and its recovery codes, `agents` and `agent_tokens` (the AI agents let in; only the SHA-256 of their tokens), `invites`, `password_resets`, `signups` (sign-ups waiting on their email link), `audit_events`. Made by goose too: `blocks` (who blocked whom, a row for each way). kipitrek's own: `hikes` (`visibility` caps how far the hike shows, through its owner and everyone tagged, NULL to follow their profiles; set by the owner, or by a link to kipitid before 2.7.0), `friendships` (one row per pair, accepted or pending), `hike_participants` (friends tagged on a hike, with a `visibility` capping it through them likewise), `hike_labels` (the owner's free-form labels; "labels" because tagging means adding a friend), `kipitid_cursors` (how far the copy of each kipitid's people goes: its `epoch` and `seq`).
- Upgrading from 1.8.0 moves the accounts into those tables, keeping passwords, admins, bans, kipitid links and owed links, sign-out times and pending reset and invite links (an invite stays an account with a reset link; its 1.8.0 link opens "Choose a new password"); sessions end. Sign-ups 1.8.0 still held for their email link, with nothing of their own, are deleted: the module doesn't check verification, so they would sign in.
- **Take a backup of the database before upgrading. To roll back, restore that backup: never start 1.8.0 on the migrated database**, which it would corrupt (AutoMigrate re-adds its columns, the kipitid sync makes the people again, and a new admin is promoted). Deploy this upgrade with `strategy: Recreate`, not a rolling update, so no 1.8.0 pod runs on the migrated schema. The migration's goose Down (tested, but no command runs it) would lose sessions, passkeys, authenticator apps and recovery codes, invites made since, the audit log, pending sign-ups, identities past the first of an account, and groups other than `admin`.
- Avatars are kipitidy's critters, drawn from the person's id at kipitid when connected to it (`users.avatar_id`, so they
  look the same in every app), else from the user id, or the person's picture there; there is no picture upload here.
- **Blocking someone**, from their profile, hides you from each other: profiles show no hikes, and hikes, comments,
  kudos and notifications (past ones too) of the other are gone from every list and count. Any friendship ends. They
  aren't told: they see someone who isn't a friend and keeps everything private. A friend request they send stays
  pending, and only they see it. Unblocking, from the profile or the Friends page, brings no friendship back.
  - A hike both are on (its owner, or tagged) stays both's, with its track and who was there; only what the other wrote
    on it is hidden. On anyone else's hike, the two don't see each other's name or comments.
  - A hike whose owner is on the other side of a block is hidden even when a friend of yours is tagged on it.
  - Public hikes stay public: signed out, anyone can open them.
- A hike is visible to whoever may see its owner's hikes or those of a tagged participant, as far as the hike's own visibility and the cap through that person allow (kudos and comments included): the owner can keep a hike to fewer people than their profile, never open it to more, and its owner and the people tagged always see it; anything else answers 404. A profile lists the hikes that show through that person.
- The bell lists kudos, comments, tags and friend requests, read from the tables that hold them: undone, they are gone.
  Only what was read is stored (`notification_reads`). The app asks for the unread count every minute.
- Hike tracks are stored as `geometry(MultiLineStringZ, 4326)` with a GiST index; the original GPX is kept in `gpx_raw`. A FIT file is turned into GPX first, and only that GPX is kept.
- Stats derived from the GPX (elevation loss, min/max elevation, moving time, and best efforts: the fastest 1, 5, 10, 21.1 and 42.2 km in `hike_best_efforts`, and the zoom-14 tiles crossed in `hike_tiles`) are computed on import and stamped with `derived_version`; on startup a background job recomputes hikes stored by an older version (bump `hike.DerivedVersion` when adding one).
- A planned route's duration is estimated from its slopes (5 % steps), at the pace of your own timed hikes on each
  (`hikes.pace`, `GET /api/pace`, `web/src/features/hikes/estimate.ts`). Under an hour of them, it is an average hiker's:
  Tobler's hiking function. Breaks aren't counted.
- `GET /api/hikes/tracks` returns a simplified GeoJSON `FeatureCollection` (`ST_SimplifyPreserveTopology`) for the map.
- A hike with `planned` set is a route not walked yet: it shows (dashed) on the map but is left out of stats, records, tiles, summits and repeated routes until marked done. Only the route of a planned GPX is kept: timestamps and sensor data (heart rate, cadence, temperature) are dropped, since they belong to whoever recorded it. Marking it done can take the GPX recorded on the walk, which replaces the route.
- Peaks come from OpenStreetMap (`natural=peak` nodes with a name) and are loaded per region with `kipitrek import-peaks -bbox minLon,minLat,maxLon,maxLat` (same environment as the server; `-overpass` picks another Overpass instance). Summits are matched on demand, so new peaks apply to past hikes too.

### The hike being recorded

The recorder (`web/src/features/record/`) keeps the hike under way in the browser until it is saved: the server knows
nothing of it before. Losing it is the worst that can happen here, so:

- The track in memory is the truth, and IndexedDB follows (`db.ts`): a row per recording in `recordings`, keyed by its
  start, and a row per point in `points`. A new point writes itself and the recording's row, never the whole track, in
  one transaction flushed to the disk: a reload or a crash loses the last point or two at most.
- One writer (`save` in `store.ts`) brings IndexedDB up to what is in memory, so a pause, a reset and a point can't
  overtake each other. When a write fails, the app says so at once, on every page, goes on recording in memory, and
  tries again with all that is missing at each position.
- One tab at a time has the recording (a Web Lock, held until it is saved or discarded). Another tab says it is open
  elsewhere, and goes on with it once the first is closed.
- Up to 2.9.1 the whole track was in localStorage. One found there is moved, and removed once IndexedDB has all of it.
  An older version of the app can't read IndexedDB: a hike under way during a rollback only shows again after the next
  upgrade.
- Signing out leaves the recording on the device, for whoever signs in there next: it stops meanwhile, then goes on.

A 12-hour hike at a point a second (43,200 points, a 4.4 MB GPX), measured on a desktop computer: each point wrote 3 MB
to localStorage by the end, and now writes about 0.1 kB.

### API

`/api/social/*`, kudos and comments are the routes every kipit-labs app shares (`kipitid/social/socialhttp`), answered
with kipitrek's sessions and error JSON; a malformed id there is a `404`.

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/auth/state` | the accounts module's state (`setupRequired`, `registrationOpen`, `emailEnabled`, `passkeys`, `localOff`, `user?`, `adminAccess?`, `mfa?`…) with `oidc`, the provider's issuer when set, `kipitid` true when it is kipitid, `account`, kipitid's account page (`<issuer>/account?from=<client id>`), and `theme`, the look kipitid's admin has the app take |
| | `/mcp`, `/.well-known/oauth-…` | the AI agents' tools (`delivery/mcp`), for an agent's token alone, and how agents get one (the accounts module's) |
| | `/api/auth/…`, `/api/me/…`, `/api/invites/…`, `/api/admin/users…`, `/api/admin/invites…`, `/api/admin/groups`, `/api/admin/audit` | the accounts module's routes (`accountshttp`, see its `routes.go`): setup, sign-in, sign-up and its email check, resets, recovery, second factors, passkeys, sessions, invites, members, bans, the audit log (`/api/admin/audit`). JSON bodies need `Content-Type: application/json`. `routes_test.go` checks each one's access |
| POST | `/api/kipitid/poke` | connected to kipitid only: `202`, and the app pulls kipitid's changes (once a second at most) |
| GET | `/api/world/v1/app` | connected to kipitid only, as the rest of `/api/world/v1`: `{"app": "kipitrek"}`, for a kipit app that knows this one by its client id alone |
| GET | `/api/world/v1/hikes` | with a pass of kipitid's as `Authorization: Bearer`, the person's planned hikes: `[{id, name, distanceM, elevationGainM, elevationLossM, maxEleM?, walkS, near, profile?}]`; `near` is the middle of where it goes, `[lon, lat]`, `walkS` the time to walk it at their pace, `profile` up to about 100 `[distance, height]` in meters (the first 20 hikes) |
| GET | `/api/world/v1/hikes/{id}` | with a pass, one of them with its `track` too: segments of `[lon, lat]` or `[lon, lat, height]`, up to about 1,500 points. `404` when it isn't theirs, or is walked |
| GET | `/api/world/v1/walks` | with a pass, `?from=&to=` (RFC 3339, both needed): the hikes the person recorded that started then, `[{id, name, startedAt, durationS, distanceM, elevationGainM}]`. Not those they are only tagged on |
| GET | `/api/world/v1/walks/{id}` | with a pass, one of them with its `track`: segments of `[lon, lat, seconds since startedAt, meters from the start]`, up to about 1,500 points. `404` when it isn't theirs, is only planned, or has no times |
| GET | `/api/auth/oidc/start` | `?next=/page`: sends the browser to the provider to sign in |
| GET | `/api/auth/oidc/callback` | signs in or makes the account, then lands on `next`; the email of an account made here lands on `/link-account`; a failure on `/login?external_error=<code>`. Refused or expired sign-ins count against the network like failed password sign-ins (then `too_many_attempts`) |
| PATCH | `/api/me` | `{name}` to set the display name (up to 80 characters, empty clears it), `{visibility}` to set who sees your hikes, null for the same as at kipitid (`404` when it hasn't said yet), `{language}`; name and language are `404` for an account kipitid signs in, edited at kipitid |
| GET | `/api/me/sessions` | your live sessions (`id`, `userAgent`, `ip`, `createdAt`, `lastUsedAt`, `expiresAt`, `current`), most recently used first |
| DELETE | `/api/me/sessions/{id}` | sign out one of your other devices; the current session is refused |
| DELETE | `/api/me/sessions` | sign out every device but this one |
| DELETE | `/api/me` | `{password}`; permanently deletes the account with its hikes, tags, friendships, kudos and comments, and signs out. A provider account sends `""` and needs a provider sign-in in the last 10 minutes, else `403` `code: reauth_required`; connected to kipitid, it leaves kipitrek only (its friendships stay) |
| GET | `/api/hikes` | your hikes and those you are tagged on, with stats, bounds, `owner` and `participants` |
| POST | `/api/hikes` | multipart `files` (one or more GPX or FIT), per-file results; `?planned=true` stores them as planned routes, without times or sensor data. A hike you already have (same track, started within 2 min; planned routes: same track) is `code: duplicate` with `duplicate {id, name}` and isn't stored, unless `?force=true` |
| GET | `/api/hikes/tracks` | GeoJSON of all tracks |
| GET | `/api/hikes/export` | zip of the original GPX of every hike you own, named `YYYY-MM-DD name.gpx` |
| POST | `/api/hikes/export` | `{ids}` (up to 1000): the same zip, limited to those hikes you own |
| POST | `/api/hikes/delete` | `{ids}` (up to 1000): deletes those you own, skipping the others; returns `{deleted}` |
| GET | `/api/labels` | labels on your hikes, most used first |
| GET | `/api/tiles` | `{zoom, hikes: {id: [[x, y], …]}}`: the zoom-14 map tiles each of your hikes passes through |
| GET | `/api/summits` | every peak you reached (track within 50 m), with the hikes that went over it |
| GET | `/api/feed` | `{hikes, next}`: 20 recent done hikes from friends who share theirs and hikes you were tagged on; pass `?after=<next>` for the following page |
| GET | `/api/hikes/{id}` | one hike with `owner`, `participants` and `interactions` (`{kudos, comments, kudoed}`); readable signed out when shared publicly |
| GET | `/api/hikes/{id}/gpx` | the original GPX file, for whoever can see the hike |
| GET | `/api/hikes/{id}/card.png` | 1200×630 link preview of the hike (track and stats), for whoever can see it |
| GET | `/api/hikes/{id}/summits` | the named peaks the hike went over, highest first |
| GET | `/api/hikes/{id}/profile` | columnar series (distance, time, speed, elevation, HR, cadence, temperature) + summary, from the stored GPX |
| PATCH | `/api/hikes/{id}` | any of `{name, notes, labels, visibility}`; `visibility` (`private`, `friends`, `public`, or empty to follow the profile) only narrows who the profiles show it to; labels are lowercased, deduplicated and sorted, `[]` clears them |
| POST | `/api/hikes/{id}/done` | mark a planned hike as walked; optional multipart `file` (the recorded GPX or FIT) replaces its route |
| DELETE | `/api/hikes/{id}` | delete a hike |
| GET | `/api/hikes/{id}/similar` | your other hikes along the same route (tracks within 200 m of each other, either direction) |
| PUT / DELETE | `/api/hikes/{id}/kudos` | give or take back kudos on a hike you can see |
| GET | `/api/hikes/{id}/comments` | comments with their authors, oldest first; readable like the hike |
| POST | `/api/hikes/{id}/comments` | `{body}` (up to 1000 characters; `code: comment_empty` / `comment_too_long`), on a hike you can see |
| DELETE | `/api/hikes/{id}/comments/{commentId}` | by its author or the hike's owner; `404` when there is none |
| PUT | `/api/hikes/{id}/participants/{userId}` | tag a friend on your hike |
| DELETE | `/api/hikes/{id}/participants/{userId}` | untag (owner, or the participant themselves) |
| GET | `/api/social/people/{id}` | profile: `user` (`id`, `name`, `picture?`, `avatarId?`), `visibility`, `relation`, `canView`; signed out only when public |
| GET | `/api/users/{id}` | their user card with `createdAt` (hiking since) and `joined` (false: not on kipitrek yet), found like their profile |
| GET | `/api/users/{id}/hikes` | their hikes, if visible to you |
| GET | `/api/users/{id}/hikes/tracks` | GeoJSON of their tracks, if visible to you |
| GET | `/api/social/connections` | `{friends, incoming, outgoing}`, newest first |
| PUT | `/api/social/friends/{id}` | send a friend request, or accept theirs (`{relation}`); `code: self_friend` for yourself, `unblock_first` for someone you blocked |
| DELETE | `/api/social/friends/{id}` | unfriend, cancel or decline; `404` when there is none |
| GET | `/api/social/people/{id}/picture?v={version}` | their picture, a JPEG, by the `picture` a person has in any answer; `404` for any other version |
| GET | `/api/social/blocks` | who you blocked, newest first |
| PUT | `/api/social/blocks/{id}` | block someone, ending any friendship or request; `code: self_block` for yourself |
| DELETE | `/api/social/blocks/{id}` | unblock; `404` when you didn't block them |


### Configuration

| Variable | Default | |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres DSN |
| `PORT` | `8080` | |
| `COOKIE_SECURE` | `false` | set `true` behind HTTPS |
| `MAX_UPLOAD_MB` | `20` | per file |
| `REGISTRATION_ENABLED` | `true` | `false` makes the instance invite-only: once the admin exists, only invites add people. It covers sign-up with a password only: with a sign-in provider, whoever the provider lets in can still join, and with `LOCAL_LOGIN=false` it has no effect. kipitrek logs a warning at start in both cases |
| `SETUP_TOKEN` | random | token required to create the first admin, instead of the one printed in the logs |
| `SECRET_KEY` | empty | any long random string: seals the authenticator apps' keys and signs the known-device cookies. Admin pages need a second factor; without this key only a passkey can be one, and passkeys need `APP_URL` at a host name (HTTPS or localhost). With neither, kipitrek logs an error at start and no admin can open the admin pages. Keep it: changing it breaks the authenticator apps turned on |
| `ADMIN_MFA` | `true` | `false` lets admins without a second factor open the admin pages, admins from kipitid included: their password is then all it takes. Only the exact word `false` does, so a typo keeps the second factor on. kipitrek logs a warning at start |
| `AUDIT_RETENTION_DAYS` | `365` | days the audit log is kept: older events are deleted for good, at the first event after a start then once a day, except each account's last sign-in. `0` keeps it for ever |
| `APP_URL` | `http://localhost:$PORT` | public URL, used in emailed links, canonical and Open Graph links, and the sitemap. Passkeys are bound to its host name: off at an IP address |
| `REAL_IP_HEADER` | empty | header a reverse proxy sets to the client IP, e.g. `CF-Connecting-IP`, `X-Real-IP` or `X-Forwarded-For` (read right to left, past the trusted proxies) |
| `TRUSTED_PROXIES` | empty | comma-separated IPs or CIDRs allowed to set `REAL_IP_HEADER`; required with it |
| `WEATHER_URL` | `https://archive-api.open-meteo.com/v1/archive` | Open-Meteo historical API; hikes with timestamps get hourly weather along the track a day after they end. Set empty for no outbound calls |
| `ROUTER_URL` | empty | a [BRouter](https://github.com/abrensch/brouter) server's `/brouter`, for the route planner (see Self-hosting); empty: no planner, nothing is sent anywhere |
| `ROUTER_PROFILE` | `hiking-mountain` | the BRouter profile that picks the paths |
| `SMTP_HOST` | empty | mail server; without it email is off (see Self-hosting) |
| `SMTP_PORT` | `587` | `465` uses implicit TLS, other ports STARTTLS; a server on another host that doesn't offer it gets no email (see `SMTP_INSECURE`) |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | empty | no auth when empty; never sent unencrypted except to localhost |
| `SMTP_FROM` | required with `SMTP_HOST` | e.g. `kipitrek <noreply@example.com>` |
| `SMTP_INSECURE` | `false` | `true` sends in clear text to a server on another host or container without STARTTLS: whoever is on the way can read the links, so only on a network you trust. Never needed on localhost |
| `OIDC_ISSUER` | empty | OpenID Connect provider people sign in at, e.g. `https://id.example.com`; empty for passwords only (see Self-hosting) |
| `OIDC_CLIENT_ID` / `OIDC_CLIENT_SECRET` | required with `OIDC_ISSUER` | this app's client at the provider |
| `LOCAL_LOGIN` | `true` | `false` turns passwords and passkeys off, and setup, sign-up, invites and resets with them; needs `OIDC_ISSUER` |

