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

The mail adapter uses only the Go standard library and requires STARTTLS.
Set these variables in the root `.env` file before using registration:

```dotenv
AUTH_SMTP_HOST=
AUTH_SMTP_PORT=587
AUTH_SMTP_USERNAME=
AUTH_SMTP_PASSWORD=
AUTH_SMTP_FROM=
AUTH_PUBLIC_URL=http://localhost:3001
AUTH_COOKIE_SECURE=false
```

For Vite development, set `AUTH_PUBLIC_URL=http://localhost:5173`; for
Compose, use `http://localhost:3001`. In the private OCI tunnel setup,
set `AUTH_PUBLIC_URL=http://localhost:13001` and configure SMTP in
`.env.oci`. That deployment sets the Secure cookie flag automatically.
Keep SMTP credentials in environment files that are excluded from Git.
No provider has been selected or charged automatically; the app sends
no mail until SMTP is configured.

## Existing behavior and limitations

The current payment/review data model is shared across authenticated
accounts. Authentication protects the console and API but does not add
tenant-level ownership or data partitioning. Keep this project in its
private demo environment; do not use real financial or personal data
until authorization scopes, account ownership and production operations
are designed separately.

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
