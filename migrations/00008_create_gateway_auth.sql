-- +goose Up
CREATE TABLE gateway_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    first_name TEXT NOT NULL,
    last_name TEXT NOT NULL,
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    email_verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT gateway_users_name_length CHECK (
        length(first_name) BETWEEN 1 AND 100
        AND length(last_name) BETWEEN 1 AND 100
    )
);

CREATE TABLE gateway_sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX gateway_sessions_user_id_idx ON gateway_sessions(user_id);
CREATE INDEX gateway_sessions_expires_at_idx ON gateway_sessions(expires_at);

CREATE TABLE gateway_email_verification_tokens (
    token_hash BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX gateway_email_verification_user_id_idx
    ON gateway_email_verification_tokens(user_id);

CREATE TABLE gateway_password_reset_tokens (
    token_hash BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX gateway_password_reset_user_id_idx
    ON gateway_password_reset_tokens(user_id);

-- +goose Down
DROP TABLE gateway_password_reset_tokens;
DROP TABLE gateway_email_verification_tokens;
DROP TABLE gateway_sessions;
DROP TABLE gateway_users;
