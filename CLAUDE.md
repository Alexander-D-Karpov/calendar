# Working in this repo

Go calendar and todo server, deployed at https://calendar.akarpov.ru.

## Conventions

- No comments except where something non-obvious needs explaining. Existing
  comments say *why*, not *what*; match that.
- Imports at the top. Follow the package conventions already in use:
  `domain.Opt` for patches, `mapErr`/`affected` in the store, `recordChange`,
  `site.Fail`/`site.Retry`, `web.Option`.
- Every new template goes through `web.Renderer` and needs a case in
  `internal/web/render_test.go`, which is the only thing that parses them.
- Run `make vet && make test` after each change. `make test-integration` needs
  `TEST_DATABASE_URL`; locally that is
  `postgres://sanspie@localhost:5432/calendar_test?sslmode=disable`.

## Generated, never hand-edited

CI fails on drift:

| Artefact | Regenerate |
| --- | --- |
| `internal/db/sqlc` | `make sqlc` (sqlc v1.31.1) |
| `web/static/css`, `web/static/js` | `make web` |
| `web/static/vendor/swagger-ui` | `make vendor-swagger` |

`api/openapi.yaml` is held to the routes by tests: an undocumented endpoint, a
missing `x-scope`, or a handler whose types drift from its schema fails the
suite.

## CSS

Sources are in `web/src/css`, one bundle for every page. The layers `base`,
`components`, `pages` decide who wins, so a rule in `pages` beats a component
whatever its selector. `slots.css` is outside the layers and only on pages with a
calendar. There are no inline styles: the CSP forbids them and a test checks.

`720px` is the one breakpoint. It is `phoneBelow` in `internal/web/viewport.go`,
`PHONE` in `web/src/ts/dom.ts` and the media queries; change all three.

## Front end

`web/src/ts/app.ts` starts every module, and a module does nothing on a page
without its markup. `enhance` runs a setup on the page and again on every
fragment that arrives later. Changes go through `refresh` in `live.ts`, which
swaps the `[data-live]` region and keeps the scroll position.

## The calendar grid

The server lays the grid out. `internal/view/place.go` measures titles with the
same Inter files the browser uses and decides which events share a line, which
lie on top of another and how wide a day has to be, so nothing is cut off. The
script only reports the window size in the `vp` cookie. When a font size, a
padding or a bar height changes in CSS, change its constant too: text in
`internal/view/measure.go`, bars in `internal/web/calendar/people.go` and
`internal/web/shares/public.go`.

An event without duration is a `Moment`: a line at its minute, never inside
another event. Repeating events are tinted, one-offs solid, unanswered dashed.
Colours come from `view.ColorCSS`; bump `paletteVersion` when it changes.

## Friends and shared events

A friendship is two rows, one per direction, each with its own detail and
calendars. A shared event belongs to whoever made it; everybody else is in
`event_guests`. The trigger `events_guests_sync` resets the answers when the time
changes, whichever code path wrote it. What a visitor adds through a share link
is a tentative event of the owner plus a row in `event_requests`.

`timeline.Source` is the only place that decides who sees what: `Friend` for
friends, `public` for share links. Friends and guests are not in the JSON API.

## Deploying

The server is `sanspie@akarpov.ru`, checkout at `~/calendar`. Full notes in
`deploy/README.md`.

```sh
ssh sanspie@akarpov.ru
cd ~/calendar && git pull
VERSION=$(git describe --tags --always) COMMIT=$(git rev-parse HEAD) DATE=$(date -u +%FT%TZ) \
  docker compose -f docker-compose.yml -f deploy/docker-compose.monitoring.yml up -d --build
```

The monitoring overlay is required on that host: it joins the app and worker to
the Prometheus network. Without it the containers still run, but they drop off
the dashboard.

Config changes are `.env` edits followed by `up -d`; check them with
`docker compose run --rm --no-deps app config check` before restarting.

`.env` holds `SECRET_KEYS`. A database dump without it leaves every Google
connection, share link and subscription unreadable.
