# Runbook

Operational commands and checks for the local stack.

> [!NOTE]
> Estes comandos e verificacoes de fumaca (*smoke checks*) sao aplicaveis **apos** a implementacao dos servicos Go (Modulo 2 em diante). Ao clonar o repositorio inicial limpo (*scratch*), os containers Go (`gateway`, `ledger`, `fraud`, `investigator`) irao compilar, iniciar e encerrar imediatamente, restando ativos apenas os servicos de infraestrutura (Postgres, Redpanda, Grafana, Console).

## Start and stop

```bash
make up      # build and start everything
make ps      # container status
make logs    # follow logs
make down    # stop and remove volumes
```

## Smoke checks

```bash
curl -s http://localhost:8080/healthz
make demo-approved
make demo-denied
make demo-review
make demo-reviews    # review queue as JSON
make demo-feed       # global SSE feed, fire a payment in another shell
```

## Console

The first-party React/TypeScript operator console runs at
http://localhost:3001. It fires test payments (three presets), shows
the live decision feed over SSE, the review queue and the agent
investigation per case. Open a case to apply the human decision:
Approve charges the processor and writes the double entry records,
Deny closes the case without moving money.

For frontend development outside Docker, start the Go stack and run:

```bash
cd web/console
npm ci
npm run dev
```

Vite serves the UI at http://localhost:5173 and proxies Gateway paths
to http://localhost:8080.

```bash
# decide from the command line instead of the console
curl -X POST http://localhost:8080/v1/reviews/<payment_id>/decision \
  -H 'Content-Type: application/json' \
  -d '{"decision":"approved","operator":"cli"}'
```

## Monitoring

```bash
make dashboards
# business:   http://localhost:3000/d/payment-processor
# technical:  http://localhost:3000/d/payment-processor-tech
# prometheus: http://localhost:9090/targets
```

The business dashboard answers what the system decided: approval
rate, money volume, decisions, review queue, risk score
distribution, decision reasons and investigations. The technical
dashboard answers how the system runs: HTTP routes and status codes,
gRPC methods and codes, CPU, memory, goroutines, GC pauses and
Postgres pool usage per service.

All four scrape targets must be up in Prometheus. The Grafana
dashboard is provisioned from the repository, edits belong in
deploy/monitoring/grafana/dashboards, not in the UI.

A manual review response returns a payment_id. Watch the
investigation live:

```bash
make demo-stream PAYMENT_ID=<id from demo-review>
```

## Database inspection

```bash
docker compose exec postgres psql -U postgres -d payments

-- recent payments and their decisions
SELECT id, status, risk_score, reasons FROM payments ORDER BY created_at DESC LIMIT 10;

-- double entry check: every payment must balance to zero
SELECT payment_id,
       SUM(CASE direction WHEN 'debit' THEN amount_cents ELSE -amount_cents END) AS balance
FROM ledger_entries GROUP BY payment_id HAVING
       SUM(CASE direction WHEN 'debit' THEN amount_cents ELSE -amount_cents END) <> 0;

-- unpublished outbox rows, should stay near zero
SELECT count(*) FROM outbox WHERE published_at IS NULL;

-- durable consumer inbox: completed events should not be processed again
SELECT state, count(*) FROM consumer_inbox GROUP BY state;

-- reconciliation findings: all of these should be zero
SELECT
  (SELECT count(*) FROM payments p
   LEFT JOIN LATERAL (
     SELECT count(*) AS entry_count,
            COALESCE(sum(CASE direction WHEN 'debit' THEN amount_cents ELSE -amount_cents END), 0) AS balance
     FROM ledger_entries WHERE payment_id = p.id
   ) e ON true
   WHERE (p.status = 'approved' AND (e.entry_count <> 2 OR e.balance <> 0))
      OR (p.status = 'denied' AND (e.entry_count <> 0 OR e.balance <> 0))) AS invalid_terminal_payments,
  (SELECT count(*) FROM payments p WHERE p.status = 'manual_review'
   AND NOT EXISTS (SELECT 1 FROM reviews r WHERE r.payment_id = p.id)) AS missing_reviews,
  (SELECT count(*) FROM payments p
   WHERE (p.status = 'approved' AND p.processor_state <> 'succeeded')
      OR (p.status IN ('denied', 'manual_review') AND p.processor_state <> 'not_charged')) AS processor_mismatches;

-- published outbox rows are pruned after 30 days
SELECT count(*) FROM outbox WHERE published_at < now() - interval '30 days';

-- reviews and their state
SELECT payment_id, status, left(report, 80) FROM reviews ORDER BY created_at DESC LIMIT 10;
```

### Reconcile directly with Stripe

Set the Stripe **test-mode** secret key in `STRIPE_API_KEY`, then run a
one-shot check. It retrieves up to 100 persisted PaymentIntents, records the
remote status and timestamp, and exits non-zero if it finds a mismatch or a
retrieval error. It never changes payment or ledger decisions.

```powershell
$env:STRIPE_API_KEY = "sk_test_..."
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/payments?sslmode=disable"
go run ./cmd/ledger reconcile
```

With the local Compose stack, put the key in the repository `.env` and run:

```powershell
docker compose up -d --build ledger
docker compose exec ledger /service reconcile
```

The normal ledger process also reconciles a bounded batch every minute.
Fake-processor payments are skipped. Legacy approved rows without a saved
reference are searched by their `payment_id` metadata; an empty result is
reported as unresolved and retried later because Stripe Search is eventually
consistent. New rows use the stored PaymentIntent reference directly. A
mismatch is reported for operator investigation; this routine does not
refund, recapture, or rewrite local decisions. Search can lag, so a missing
result is never treated as proof that Stripe did not create the intent.
To inspect the affected records after a non-zero result:

```sql
SELECT id, processor_reference, processor_status, processor_remote_status,
       processor_reconciled_at
FROM payments
WHERE status = 'approved'
  AND (processor_reference IS NULL
   OR (processor_remote_status IS NOT NULL AND processor_remote_status <> processor_status))
ORDER BY processor_reconciled_at NULLS FIRST, created_at DESC;
```

## Kafka inspection

```bash
docker compose exec redpanda rpk topic list
docker compose exec redpanda rpk topic consume payments.events -n 5
docker compose exec redpanda rpk topic consume reviews.events -n 5
```

## Common symptoms

| Symptom | Likely cause | Check |
|---|---|---|
| every payment goes to manual_review with degraded=true | fraud service down or slow | docker compose logs fraud |
| outbox count grows | redpanda unreachable from ledger | rpk cluster health |
| reconciliation findings are nonzero | payment entries, review rows, or Kafka publication are inconsistent | inspect the reconciliation metrics and run the queries above; do not edit ledger rows manually |
| reviews stuck in pending | investigator not consuming | docker compose logs investigator |
| SSE stream silent | no events for that payment id yet | rpk topic consume reviews.events |
| 429 responses | rate limiter, 50 req/s per client IP | expected under load from one IP |

## MCP session against the investigation tools

The investigator binary doubles as an MCP server:

```bash
DATABASE_URL=postgres://postgres:postgres@localhost:15432/payments?sslmode=disable \
LEDGER_GRPC_ADDR=localhost:9001 \
go run ./cmd/investigator --mcp
```

Register it in any MCP client to call get_account_history, geo_lookup
and search_fraud_patterns interactively.

## Backup, restore and smoke checks

Run these commands from the repository root in PowerShell:

```powershell
.\scripts\backup-db.ps1
.\scripts\restore-db.ps1 -Backup .\backups\payments-YYYYMMDD-HHMMSS.dump
.\scripts\smoke-local.ps1
```

The restore script replaces the local `payments` database and requires the
operator to type `RESTORE` before continuing. Keep the dump outside Git and
verify a restore against a disposable Compose project before relying on it as
the only copy. The smoke script checks Console, Gateway, Grafana and Jaeger.

## Isolated interview demo

Run `scripts/start-demo.ps1` to start a separate Compose project at Console
port 23001, Gateway port 28080 and Grafana port 23000. It seeds a synthetic
owner, account and approved, denied and manual-review payments. Run
`scripts/reset-demo.ps1` to discard and recreate only the demo project's
database volume. The primary local project and its Postgres volume are not
affected. Demo credentials are printed by the startup script and must remain
local; they are intended only for this isolated demo environment.

For the full local test suite, run `go test ./...`, `go vet ./...`,
`go build ./...`, then from `web/console` run `npm run lint`, `npm test`,
`npm run build`, and `npm run test:e2e`. CI also runs a disposable Compose
stack and exercises two real Gateway sessions against isolated workspaces.

## Additional validation (2026-12-24)

- Console loading is split into hooks for payments, the review queue, and live activity. Payment and review tables are separate components.
- The investigation drawer shows an operational summary in Portuguese or English, with a translated recommendation and structured signals. The original free-text report remains available for audit.
- Backup and restore were exercised with a disposable Postgres instance: a value changed after backup was restored to its original value. Temporary containers and volume were removed.
- `scripts/e2e-fullstack.ps1` uses a unique project name and available ports to avoid conflicts with local and demo stacks. The full-stack run passed all three scenarios.
- Console lint, 29 unit tests, build, and simulated E2E passed.
