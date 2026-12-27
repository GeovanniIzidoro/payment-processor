# Console authentication and account flows

## What changed

The Flowstate console now has its own account entry point: email/password
login, user registration, email verification, password reset and logout.
After signing in, the account avatar opens a profile dialog with the
account name, email, verification state, creation date and account ID.
Signing out requires a separate confirmation.

The front end keeps account models in `web/console/src/domain`,
use-case orchestration in `application`, the Gateway client in
`infrastructure/http`, and React session/forms in `auth`. Portuguese
(Brazil) and English strings are in the existing locale JSON files.
The previous payment, review, theme and language flows remain in place.

## Gateway behavior

The Gateway owns the auth schema and runs the shared Goose migrations
on startup. PostgreSQL advisory locking serializes Gateway and Ledger
migrations. The migration `00008_create_gateway_auth.sql` adds the
account, session, verification-token and password-reset-token tables.

Passwords use PBKDF2-HMAC-SHA256. Sessions and action tokens are random;
only their SHA-256 digests are persisted. Sessions last 12 hours,
verification links 24 hours, and password reset links 30 minutes.
Password reset revokes existing sessions. Login is denied until the
email address has been verified.

`/v1/auth/*` is public. Payment and review endpoints under `/v1/` require
the HttpOnly session cookie. `/healthz` and `/metrics` remain public.
The cookie is SameSite=Lax and becomes Secure when
`AUTH_COOKIE_SECURE=true`. The Nginx and Caddy proxies overwrite client
IP headers for the auth rate limiter and fraud pipeline.

## Email setup

The mail adapter uses only the Go standard library. The local Compose
profile runs Mailpit and captures messages at `http://localhost:8025`;
no real email is sent. Its plaintext SMTP connection is permitted only
by the local Compose setting `AUTH_SMTP_ALLOW_INSECURE=true`.

For an external mail provider, configure the following in the root `.env`
file and keep insecure mode disabled:

```dotenv
AUTH_SMTP_HOST=
AUTH_SMTP_PORT=587
AUTH_SMTP_USERNAME=
AUTH_SMTP_PASSWORD=
AUTH_SMTP_FROM=
AUTH_SMTP_ALLOW_INSECURE=false
AUTH_PUBLIC_URL=http://localhost:3001
AUTH_COOKIE_SECURE=false
```

For Vite development with a separately running backend, set
`AUTH_PUBLIC_URL=http://localhost:5173` and configure SMTP credentials;
for Compose, use `http://localhost:3001`. In the private OCI tunnel setup,
set `AUTH_PUBLIC_URL=http://localhost:13001` and configure SMTP in
`.env.oci`. The OCI override requires a real SMTP host/sender, enforces
STARTTLS, and sets the Secure cookie flag. Keep SMTP credentials in
environment files excluded from Git. No provider has been selected or
charged automatically.

## Workspace data boundaries

Accounts, payments, reviews, and live events are scoped by workspace.
The Gateway validates membership and role for the selected workspace, and
the Ledger queries include that workspace in their database predicates.
Legacy rows were assigned to the original workspace by migration
`00011_isolate_legacy_workspace.sql`; newly created customer data is never
visible across workspaces. Internal settlement ledger accounts remain
shared infrastructure and are not exposed as customer accounts.

## Validation

Run from the repository root:

```powershell
go test ./...
go build ./...
go vet ./...
```

Run from `web/console`:

```powershell
npm test
npm run lint
npm run build
```
