CREATE TABLE user_subscriptions (
    user_id         TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    subscription_id TEXT NOT NULL,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

ALTER TABLE audit_logs ADD COLUMN outcome TEXT NOT NULL DEFAULT 'blocked'
    CHECK (outcome IN ('blocked', 'success', 'failed'));
ALTER TABLE audit_logs ADD COLUMN error_code TEXT;
