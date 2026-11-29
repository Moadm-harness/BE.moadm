-- All time columns are UTC unix microseconds.

CREATE TABLE users (
    id         TEXT PRIMARY KEY,
    email      TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL
);

CREATE TABLE magic_link_tokens (
    id         INTEGER PRIMARY KEY,
    email      TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER,
    created_at INTEGER NOT NULL
);

CREATE INDEX idx_magic_link_tokens_email_created_at ON magic_link_tokens (email, created_at);

CREATE TABLE refresh_tokens (
    id         INTEGER PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id),
    token_hash TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL
);

CREATE TABLE subscriptions (
    id                      INTEGER PRIMARY KEY,
    user_id                 TEXT NOT NULL REFERENCES users (id),
    paddle_subscription_id  TEXT NOT NULL UNIQUE,
    paddle_customer_id      TEXT NOT NULL,
    status                  TEXT NOT NULL,
    plan_code               TEXT NOT NULL,
    price_id                TEXT NOT NULL,
    billing_interval        TEXT NOT NULL,
    current_period_start    INTEGER,
    current_period_end      INTEGER,
    scheduled_change_action TEXT,
    scheduled_change_at     INTEGER,
    paddle_occurred_at      INTEGER NOT NULL,
    created_at              INTEGER NOT NULL,
    updated_at              INTEGER NOT NULL
);

CREATE INDEX idx_subscriptions_user_id ON subscriptions (user_id);

CREATE TABLE webhook_events (
    event_id    TEXT PRIMARY KEY,
    event_type  TEXT NOT NULL,
    occurred_at INTEGER NOT NULL,
    received_at INTEGER NOT NULL,
    result      TEXT
);
