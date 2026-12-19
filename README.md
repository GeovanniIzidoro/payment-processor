# Payment Processor

A payment platform built as a Go monorepo of four microservices,
with a machine learning fraud decision inside the synchronous
authorization path and an autonomous AI investigation outside it.

This repository is the reference project of a course on building
production AI systems with Go. Every component is written from
scratch on purpose: the tree model inference, the FSM orchestration,
the dynamic batcher and the MCP server are course material, not
vendored dependencies.

## Services

| Service | Port | Role |
|---|---|---|
| gateway | 8080 | Public HTTP API, rate limiting, SSE streaming |
| ledger | 9001 | Money movement, double entry, idempotency, outbox |
| fraud | 9002 | Scoring pipeline: rules, tree model, semantic cache |
| investigator | - | Investigates manual review cases with tools and RAG |
| console | 3001 | Operator web console: live feed, review queue, case detail |

Infrastructure: Postgres 16 with pgvector, Redpanda (Kafka API),
Prometheus and Grafana with a dashboard provisioned as code.

The operator console is a first-party React and TypeScript application in `web/console`. It talks only to the Gateway HTTP API and its Server-Sent Events, through a same-origin proxy. Its account flow uses email verification and SMTP-based password recovery; see [docs/authentication-console.md](docs/authentication-console.md) for setup and current limitations.

## Quick start

Requirements: Go 1.24+, Docker. Windows users work inside WSL2.

```bash
make setup          # verify tooling
make up             # build and start the full stack
make demo-approved  # a clean payment
make demo-denied    # a blocklisted card
make demo-review    # an ambiguous payment routed to investigation
```

Stream an investigation live (use the payment_id from demo-review):

```bash
make demo-stream PAYMENT_ID=<id>
```

Watch every event and the metrics:

```bash
make demo-feed    # global SSE stream of payments and reviews
make dashboards   # grafana and prometheus URLs
```

## Tests

```bash
make test              # unit tests with race detector
make up                # start the stack first
make test-integration  # end to end through the public API
make bench             # inference and batching benchmarks
make load-test         # k6 latency thresholds (requires k6)
```

The web console is included in `make up`. To run its development server
separately, start the Go stack and then run:

```bash
cd web/console
npm ci
npm run dev
```

Vite serves the UI at `http://localhost:5173` and proxies `/v1` and
`/healthz` to the local Gateway. See `web/console/README.md` for the
frontend layers, scripts and container build.
For local account verification, Compose starts Mailpit with the `local`
profile; open `http://localhost:8025` to read captured verification and
password-reset messages. Those messages are not delivered to real inboxes.

## Optional integrations

Everything runs offline by default. Real integrations activate by
environment variable, see .env.example:

| Variable | Effect |
|---|---|
| ANTHROPIC_API_KEY | Claude agent investigates instead of the rule based advisor |
| STRIPE_API_KEY | charges go through Stripe test mode |
| SLACK_WEBHOOK_URL | investigation reports post to Slack |
| RESEND_API_KEY | investigation reports go out by email |
| GEO_PROVIDER=ipapi | real IP geolocation through ipapi.co |
| AUTH_SMTP_* | account verification and password reset email delivery (STARTTLS) |

## MCP server

The investigation tools are exposed over the Model Context Protocol:

```bash
go run ./cmd/investigator --mcp
```

Any MCP client can then call get_account_history, geo_lookup and
search_fraud_patterns against the running stack.

## Documentation

- docs/architecture.md, the system design and failure policy
- docs/adr, every significant decision with its tradeoffs
- docs/runbook.md, operating and debugging the local stack
- docs/diagrams, Excalidraw sources and SVG exports
