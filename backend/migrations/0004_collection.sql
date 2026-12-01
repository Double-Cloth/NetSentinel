CREATE TABLE log_sources (
  id TEXT PRIMARY KEY,
  source_ref TEXT NOT NULL UNIQUE,
  binding_hash TEXT NOT NULL CHECK(length(binding_hash) = 64),
  name TEXT NOT NULL,
  enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
  interval_seconds INTEGER NOT NULL CHECK(interval_seconds BETWEEN 30 AND 3600),
  format TEXT NOT NULL,
  year INTEGER NOT NULL,
  timezone TEXT NOT NULL,
  row_version INTEGER NOT NULL CHECK(row_version > 0),
  file_generation TEXT NOT NULL DEFAULT '',
  next_offset INTEGER NOT NULL DEFAULT 0 CHECK(next_offset >= 0),
  next_line INTEGER NOT NULL DEFAULT 1 CHECK(next_line > 0),
  anchor_hash TEXT NOT NULL DEFAULT '',
  next_at INTEGER,
  last_success_at INTEGER,
  last_error TEXT NOT NULL DEFAULT '',
  backlogged INTEGER NOT NULL DEFAULT 0 CHECK(backlogged IN (0,1))
);
CREATE INDEX log_sources_due ON log_sources(next_at, id) WHERE enabled = 1;

CREATE TABLE collection_attempts (
  id TEXT PRIMARY KEY,
  source_id TEXT NOT NULL REFERENCES log_sources(id),
  source_version INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('scheduled','retry','test')),
  status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','failed')),
  actor_id TEXT REFERENCES users(id),
  request_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  finished_at INTEGER,
  batch_id TEXT REFERENCES datasets(id),
  consumed_bytes INTEGER NOT NULL DEFAULT 0,
  valid_lines INTEGER NOT NULL DEFAULT 0,
  ignored_lines INTEGER NOT NULL DEFAULT 0,
  error_lines INTEGER NOT NULL DEFAULT 0,
  error_code TEXT NOT NULL DEFAULT '',
  preview_json TEXT CHECK(preview_json IS NULL OR json_valid(preview_json))
);
CREATE UNIQUE INDEX collection_one_active ON collection_attempts(source_id) WHERE status IN ('queued','running');
CREATE INDEX collection_history ON collection_attempts(source_id, created_at DESC, id);

CREATE TABLE collection_batches (
  dataset_id TEXT PRIMARY KEY REFERENCES datasets(id),
  source_id TEXT NOT NULL REFERENCES log_sources(id),
  generation TEXT NOT NULL,
  start_offset INTEGER NOT NULL CHECK(start_offset >= 0),
  end_offset INTEGER NOT NULL CHECK(end_offset > start_offset),
  first_line INTEGER NOT NULL CHECK(first_line > 0),
  UNIQUE(source_id, generation, start_offset)
);
CREATE TRIGGER collection_batches_no_update BEFORE UPDATE ON collection_batches BEGIN SELECT RAISE(ABORT, 'immutable batch'); END;
CREATE TRIGGER collection_batches_no_delete BEFORE DELETE ON collection_batches BEGIN SELECT RAISE(ABORT, 'immutable batch'); END;

CREATE TABLE collection_requests (
  actor_id TEXT NOT NULL REFERENCES users(id),
  operation TEXT NOT NULL,
  request_key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  response_json TEXT NOT NULL CHECK(json_valid(response_json)),
  PRIMARY KEY(actor_id, operation, request_key)
);

CREATE TABLE count_drafts (
  rule_id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL CHECK(revision > 0),
  spec_json TEXT NOT NULL CHECK(json_valid(spec_json)),
  spec_hash TEXT NOT NULL CHECK(length(spec_hash) = 64),
  updated_at INTEGER NOT NULL
);
