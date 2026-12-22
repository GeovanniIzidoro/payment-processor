---
name: payment-processor-qa
description: Run and report end-to-end quality checks for this Go payment processor and its React console, especially before committing or releasing changes.
---

# Payment Processor QA

Use this skill when validating changes across the payment processor. Identify which services and interfaces changed, then run the applicable checks from the repository root. For a requested full-system QA pass, run every check below and report skipped checks with the reason.

## Automated checks

Run the console checks from `web/console`:

```powershell
npm run lint
npm test
npm run build
```

Run the Go checks from the repository root:

```powershell
go test ./...
go build ./...
go vet ./...
```

If a root-wide Go command fails on untracked scratch files, preserve those files and repeat the checks against the project's source packages (`./cmd/... ./internal/... ./pkg/... ./migrations/... ./proto/gen/go/...`). Report both the root-wide failure and the scoped result.

Fix failures caused by the current change and repeat the relevant check. Do not report a check as passing unless its command completed successfully.

## Local system smoke checks

Inspect the local Compose stack with `docker compose ps`. If the user asks for runtime QA and the local stack is stopped, start or rebuild it with `docker compose --profile local up --build -d`; never remove volumes as part of QA.

Check the Gateway at `http://localhost:8080/healthz` and the local console at `http://localhost:5173/` (Vite) or `http://localhost:3001/` (Compose). The Vite proxy in `web/console/vite.config.ts` forwards `/v1` and `/healthz` to `http://localhost:8080`. `ECONNREFUSED` in Vite means that proxy target is not accepting connections; Vite itself may still be running.

When exercising authenticated or payment flows, use only the local development stack and temporary test identities. Avoid relying on seeded customer accounts; the user supplies an account UUID and the Ledger creates the sandbox account during authorization. Do not use production services or credentials.

## Reporting

Summarize the commands run, their results, and any runtime checks that could not be completed. Separate static/unit/build results from live service checks; do not claim the system is bug-free based only on passing tests.
