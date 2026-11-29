-- paddle_occurred_at is the unix-microsecond version used to order Paddle states; the other time columns use the TEXT format.
CREATE TABLE subscriptions (
    id                      TEXT PRIMARY KEY,
    account_id              TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    paddle_subscription_id  TEXT NOT NULL UNIQUE,
    paddle_customer_id      TEXT NOT NULL,
    status                  TEXT NOT NULL CHECK (status IN ('active', 'trialing', 'past_due', 'paused', 'canceled')),
    plan_code               TEXT NOT NULL,
    price_id                TEXT NOT NULL,
    billing_interval        TEXT NOT NULL,
    current_period_start    TEXT,
    current_period_end      TEXT,
    scheduled_change_action TEXT,
    scheduled_change_at     TEXT,
    paddle_occurred_at      INTEGER NOT NULL,
    created_at              TEXT NOT NULL,
    updated_at              TEXT NOT NULL,
    CHECK ((scheduled_change_action IS NULL) = (scheduled_change_at IS NULL))
);

CREATE INDEX subscriptions_account_created_at ON subscriptions (account_id, created_at);

CREATE TABLE subscription_webhook_events (
    event_id    TEXT PRIMARY KEY,
    event_type  TEXT NOT NULL,
    occurred_at TEXT NOT NULL,
    received_at TEXT NOT NULL,
    result      TEXT
);
