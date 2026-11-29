ALTER TABLE accounts ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1));

CREATE TABLE presets (
    id                  TEXT PRIMARY KEY,
    seller_id           TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    title               TEXT NOT NULL,
    description         TEXT NOT NULL,
    price_krw           INTEGER NOT NULL CHECK (price_krw >= 0),
    listed              INTEGER NOT NULL CHECK (listed IN (0, 1)),
    approved_version_id TEXT,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL,
    deleted_at          TEXT,
    FOREIGN KEY (id, approved_version_id) REFERENCES preset_versions (preset_id, id) ON DELETE RESTRICT
);

CREATE INDEX presets_public ON presets (created_at, id)
    WHERE deleted_at IS NULL AND listed = 1 AND approved_version_id IS NOT NULL;
CREATE INDEX presets_seller_created ON presets (seller_id, created_at, id);

CREATE TABLE preset_versions (
    id            TEXT PRIMARY KEY,
    preset_id     TEXT NOT NULL REFERENCES presets (id) ON DELETE RESTRICT,
    source_type   TEXT NOT NULL CHECK (source_type IN ('zip', 'git')),
    repo_url      TEXT,
    repo_ref      TEXT,
    file_name     TEXT NOT NULL,
    file_size     INTEGER NOT NULL CHECK (file_size > 0),
    sha256        TEXT NOT NULL,
    status        TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    reject_reason TEXT CHECK (status <> 'rejected' OR reject_reason IS NOT NULL),
    reviewed_by   TEXT REFERENCES accounts (id) ON DELETE RESTRICT,
    reviewed_at   TEXT,
    created_at    TEXT NOT NULL,
    UNIQUE (preset_id, id)
);

CREATE UNIQUE INDEX preset_versions_one_pending ON preset_versions (preset_id) WHERE status = 'pending';
CREATE INDEX preset_versions_status_created ON preset_versions (status, created_at, id);
CREATE INDEX preset_versions_preset_created ON preset_versions (preset_id, created_at, id);

CREATE TABLE purchases (
    id                    TEXT PRIMARY KEY,
    preset_id             TEXT NOT NULL REFERENCES presets (id) ON DELETE RESTRICT,
    buyer_id              TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    seller_id             TEXT NOT NULL REFERENCES accounts (id) ON DELETE RESTRICT,
    amount_krw            INTEGER NOT NULL CHECK (amount_krw >= 0),
    status                TEXT NOT NULL CHECK (status IN ('pending', 'paid', 'refunded')),
    paddle_transaction_id TEXT UNIQUE CHECK (amount_krw = 0 OR paddle_transaction_id IS NOT NULL),
    created_at            TEXT NOT NULL,
    paid_at               TEXT,
    refunded_at           TEXT
);

CREATE UNIQUE INDEX purchases_one_active ON purchases (preset_id, buyer_id) WHERE status IN ('pending', 'paid');
CREATE INDEX purchases_buyer_preset_status ON purchases (buyer_id, preset_id, status);
CREATE INDEX purchases_buyer_created ON purchases (buyer_id, created_at, id);

CREATE TABLE webhook_events (
    event_id    TEXT PRIMARY KEY,
    received_at TEXT NOT NULL
);
