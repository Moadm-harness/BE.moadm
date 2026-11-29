CREATE TABLE providers (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    category           TEXT NOT NULL CHECK (category IN ('paas', 'iaas', 'edge', 'baas')),
    summary            TEXT NOT NULL,
    website            TEXT NOT NULL,
    pricing_summary    TEXT NOT NULL,
    free_tier          TEXT NOT NULL,
    pricing_as_of      TEXT NOT NULL,
    pricing_source_url TEXT NOT NULL,
    korea_region       TEXT NOT NULL
);

CREATE TABLE provider_points (
    id          INTEGER PRIMARY KEY,
    provider_id TEXT NOT NULL REFERENCES providers (id),
    kind        TEXT NOT NULL CHECK (kind IN ('pro', 'con', 'feature')),
    text        TEXT NOT NULL,
    ord         INTEGER NOT NULL
);

CREATE INDEX provider_points_by_provider ON provider_points (provider_id, kind, ord);

CREATE TABLE reviews (
    id           INTEGER PRIMARY KEY,
    provider_id  TEXT NOT NULL REFERENCES providers (id),
    source_type  TEXT NOT NULL CHECK (source_type IN ('community_global', 'community_kr', 'review_site', 'blog')),
    source_name  TEXT NOT NULL,
    url          TEXT NOT NULL,
    title        TEXT NOT NULL,
    excerpt      TEXT NOT NULL,
    sentiment    TEXT NOT NULL CHECK (sentiment IN ('positive', 'negative', 'mixed')),
    topics       TEXT NOT NULL,
    published_at TEXT NOT NULL,
    verified_at  TEXT NOT NULL,
    ord          INTEGER NOT NULL,
    UNIQUE (provider_id, url)
);

CREATE TABLE account_subscriptions (
    account_id      TEXT PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    subscription_id TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
