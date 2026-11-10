ALTER TABLE movies ADD COLUMN kind TEXT NOT NULL DEFAULT 'filmes';
ALTER TABLE movies ADD COLUMN source_label TEXT;
ALTER TABLE movies ADD COLUMN source_url TEXT;

CREATE TABLE sync_files (
    path TEXT PRIMARY KEY,
    content_hash TEXT NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
