# Hoppa: guide for contributors and coding agents

This repository is the central server and the web console. The Windows agent is
a separate repository, `hoppa-agent`. Read `README.md` for how the parts fit
together.

## Layout

- `server/`: Go server. Agent hub, relay, REST API, sign-in, agent certificates.
  The code is in `server/core/`, and `server/core/db.go` owns the database schema.
- `libs/proto/`: wire protocol. The agent repository has an identical copy.
- `web/`: Next.js and Material UI console. See also `web/AGENTS.md`.
- `deploy/`, `docker-compose*.yml`: Caddy and the Docker deployment.
- `docs/`: branding, translations and the architecture drawing.

## Checks

Run these before you finish a change:

```sh
go vet ./... && go test ./...
cd web && npm run lint && npm run build
```

## Rules

- Keep changes small and on topic. Do not reformat or refactor unrelated code.
- **Protocol:** change `libs/proto` in both repositories together. Older agents
  must keep working: add fields, never rename or remove them.
- **Database:** add tables and columns in `server/core/db.go`. Upgrades must
  work on an existing database.
- **Security:** check permissions on the server for every API route; hiding
  something in the console is not enough. Never log PINs, tokens, passwords or
  keys.
- **Errors:** handle them or return them. Log lines that a peer can trigger
  repeatedly must be rate limited.
- **Texts:** everything users see is translated. Add keys to both `en.json` and
  `sv.json` in `web/src/locales/` or `server/core/locales/`. Logs are in English.
- **Branding:** do not hard-code a product name, colour or logo in the
  interface; use the brand (`docs/branding.md`). Never commit an organisation's
  logo or coat of arms.
- **Secrets:** `.env`, `certs/` and `config/` are never committed. New settings
  go in `.env.example` with a safe example value.
- **Tests:** add one for each bug fix and for new behaviour in the server.
