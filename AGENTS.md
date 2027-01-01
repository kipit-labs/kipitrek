# kipitrek

All your hikes on one map. Go API + embedded React app, PostgreSQL + PostGIS. Part of kipit-labs. `README.md` has
the architecture, data model, API and configuration: keep it current with every change.

## Rules
- Clean architecture, dependencies point inward: `domain` (entities, ports, errors) has no framework imports;
  `usecase` holds the logic; `infrastructure` the adapters (GORM/PostGIS, GPX, FIT, SMTP, Open-Meteo, Overpass);
  `delivery/http` the handlers and DTOs. Wiring only in `cmd/kipitrek/main.go`. Handlers never touch GORM.
  depguard in `.golangci.yml` enforces it: never `//nolint` it, fix the dependency.
- AI agents reach the app through `/mcp` alone (`delivery/mcp`): thin tools over the use cases, on the person's own
  hikes. A tool never answers with a track or coordinates; one that writes needs the `write` scope; none imports, deletes
  or touches accounts. Letting agents in is the accounts module's.
- `/api/world/v1/` (`delivery/http/world.go`) answers other kipit apps' servers: kipitid's pass is the only credential, and
  it reads the person's own hikes, planned, or recorded between two times, and nobody else's. The app asking shares one
  only when its owner says so.
- Interfaces only where the code meets the outside (database, mail, HTTP APIs, files, clock when it matters), declared
  by the side that uses them. No interface for code with one implementation inside the app.
- Files stay under 500 lines (revive, oxlint); split by concern, not by size. `web/src/components/ui/` is vendored
  (mapcn, shadcn): edit sparingly, don't restructure.
- Schema: kipitrek's own tables are GORM AutoMigrate, additive changes only, no destructive migration without
  asking. The accounts' tables are the accounts module's, made by goose (`postgres/migrations/`, run before
  AutoMigrate); a change there is a new goose file with its Down, tested from the old schema
  (`migrate_integration_test.go`).
- Accounts (sign-in, sign-up, sessions, second factors, invites, members, bans, audit) are kipitid's accounts module
  (`accountshttp` routes, `postgres.Accounts` store) and `@kipit-labs/accounts` pages: don't rebuild them here; what
  the module lacks is reported to kipitid. kipitrek adds only its profile fields (`PATCH /api/me`).
- Stats derived from the stored GPX are stamped with `hike.DerivedVersion`: bump it when adding or changing one, a
  background job recomputes older hikes.
- A planned hike stays out of stats, records, tiles, summits and repeated routes; a planned GPX keeps the route only
  (no times, no sensor data).
- UI components come from `@kipit-labs/kipitidy` (imported per file: `@kipit-labs/kipitidy/button`), themed by its
  `theme.css`. `web/src/components/ui/` only holds what the kit lacks (map, chart, command, popover…); a component
  every kipit-labs app could use goes into the kit instead. Connected, kipitid's theme may replace the kit's tokens
  (`features/layout/Theme.tsx`).
- Every UI string goes through react-i18next, in both `web/src/locales/en.json` and `fr.json` (French plurals need
  `_many` too); API errors carry a `code` with a translation. Tests enforce both.
- Mobile first: the PWA runs on iPhone (WebKit). No feature that needs a native wrapper.
- Outbound calls are optional: each external service has an env var that turns it off when empty.
- The website's demo is this server built for WebAssembly (`cmd/kipitrek/demo_js.go`, `web/src/demo`): everything `wire()`
  reaches must build with `GOOS=js GOARCH=wasm` (`make demo`), and work with one database connection. Never fake a route
  for it: its made-up hikes go in through the API (`web/src/demo/seed.ts`).

## Testing
The tests are the safety net that lets agents change code: a change is done when `make cover`, `make e2e` and
`make lint` pass, run, not assumed. Five layers, each one required for what it covers:

| Layer | Where | Covers |
|---|---|---|
| Unit | `usecase/*/*_test.go`, fakes in `fakes_test.go` | business rules, edge cases |
| Adapter integration | `postgres/*_integration_test.go` (PostGIS), `httptest` servers for HTTP APIs | SQL, PostGIS, outside APIs |
| HTTP contract | `delivery/http/handler/*_test.go` (`call`), `routes_test.go` (`routeAccess`) | status codes, error codes, cookies, who may call each route |
| API end to end | `cmd/kipitrek/api_integration_test.go`: the real `wire()` over HTTP on PostGIS, only email faked | user journeys across every layer |
| UI end to end | `web/e2e/*.e2e.ts` (Playwright): the real binary on PostGIS, WebKit at iPhone size and desktop Chromium, map services answered locally | user journeys in a browser, phone layout, uncaught page errors |

- A new route goes into `routeAccess`; a new user-facing flow adds or extends a journey in both end-to-end suites
  (API, and UI for what users click).
- A new page or tab is opened by `e2e/pages.e2e.ts`, with data in it: a component that throws while rendering blanks
  the page, and fails only a test that opens it.
- UI tests find elements by role and label, as users and screen readers do, never by CSS class or test id: an element
  a test cannot find by name is an accessibility bug. They wait on state or responses, never on timeouts. Any
  uncaught page error fails the test (`e2e/fixtures.ts`). Each test signs up its own account, which is deleted after; the admin is made once through the setup token
  (`e2e/global-setup.ts`).
- Write the test first and watch it fail for the right reason: a test that never failed proves nothing. For a bug,
  the failing test is the reproduction.
- Never weaken, skip or delete a test, add `//nolint`, or lower `COVERAGE_FLOOR` to get green. If a test is wrong,
  fix it in its own commit and say why in the PR.
- A refactor keeps the end-to-end, route and handler tests unchanged: editing one means behavior changed, and the
  PR says so.
- Tests are deterministic: no sleeps, no real network (outside services via `httptest` or fakes), and they clean up
  what they write in the shared dev database.
- `COVERAGE_FLOOR` only goes up: raise it when coverage does.
- Frontend logic (formatting, filters, geometry) gets vitest tests next to it.
- A new test runs repeated before it is trusted: `make e2e ARGS="--repeat-each 5"`. A flaky test is a bug, never
  retried away (`retries: 0`).

## Commands
`make dev-db` / `make dev-api` / `make dev-web` / `make test` / `make test-integration` / `make cover` / `make e2e` /
`make demo` / `make e2e-demo` / `make lint` / `make build`. CI runs `make cover` (unit + integration + floor), `make e2e`
and `make e2e-demo` (Playwright in its Docker image, no browser to install; `ARGS=` passes options, e.g.
`ARGS="--project=iphone hikes"`).
`go:embed` needs `web/dist` (`web/dist/.gitkeep` is committed). Skills (`.agents/skills/`): `feature`, `fix`, `release`.

## Workflow
Conventional commits, one PR per step; multi-step work is a stack (`gh stack`). Releases are a `chore(release): X.Y.Z`
PR bumping `VERSION` (see the `release` skill).
