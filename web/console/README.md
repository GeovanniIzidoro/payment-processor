# Operator console

The console is a standalone React + TypeScript frontend. Its folders
keep frontend responsibilities separate from the Go services:

```text
src/
  domain/              Payment, review and account models and ports
  application/         Console and authentication use cases
  infrastructure/http/ Gateway HTTP, auth HTTP and SSE adapters
  auth/                Session context, account forms and profile modal
  App.tsx              Console presentation and protected-session gate
  styles.css           responsive console styling
```

The browser only calls the Gateway. Vite proxies `/v1` and `/healthz`
to `http://localhost:8080` during development. The Nginx container
uses the same paths and proxies them to the Compose `gateway` service;
SSE buffering is disabled so live events stream immediately.

The console requires an email-verified account. Registration, login,
verification, password recovery and session logout use the Gateway's
`/v1/auth/*` endpoints. Account creation and password reset emails use
SMTP with mandatory STARTTLS; configure the `AUTH_SMTP_*` variables in
the repository `.env` file and set `AUTH_PUBLIC_URL` to the URL users
open (`http://localhost:3001` for Compose or `http://localhost:5173`
for Vite). Without SMTP configuration, account creation fails visibly
and does not leave an unusable account behind.

## Development

Start the backend stack, then from this folder:

```bash
npm ci
npm run dev
```

Open `http://localhost:5173`.

## Validation and container

```bash
npm test
npm run lint
npm run build
docker build -t payment-processor-console .
```

Compose builds this image locally and exposes the console at
`http://localhost:3001`.
