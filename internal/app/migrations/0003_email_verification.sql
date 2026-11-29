ALTER TABLE accounts ADD COLUMN email_verified_at TEXT;

-- Why: accounts that signed up before email verification existed must keep logging in.
UPDATE accounts SET email_verified_at = created_at;

CREATE TABLE email_verifications (
    token_hash TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);

CREATE INDEX email_verifications_account ON email_verifications (account_id);
