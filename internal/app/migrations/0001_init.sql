CREATE TABLE accounts (
    id            TEXT PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE CHECK (email = lower(trim(email))),
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE TABLE kits (
    id               TEXT PRIMARY KEY,
    account_id       TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    name             TEXT NOT NULL,
    tool             TEXT NOT NULL,
    survey_version   TEXT NOT NULL,
    answers_json     TEXT NOT NULL,
    composition_json TEXT NOT NULL,
    version          INTEGER NOT NULL CHECK (version >= 1),
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE INDEX kits_account_created_at ON kits (account_id, created_at);

CREATE TABLE account_keys (
    account_id     TEXT PRIMARY KEY REFERENCES accounts (id) ON DELETE RESTRICT,
    key_hash       TEXT NOT NULL UNIQUE,
    key_ciphertext BLOB NOT NULL,
    key_prefix     TEXT NOT NULL,
    created_at     TEXT NOT NULL
);
