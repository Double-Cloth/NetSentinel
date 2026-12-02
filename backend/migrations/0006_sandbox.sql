CREATE TABLE sandbox_tasks (
  id TEXT PRIMARY KEY,
  actor_id TEXT NOT NULL REFERENCES users(id),
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  idempotency_key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  request_id TEXT NOT NULL,
  snapshot_json TEXT NOT NULL CHECK(json_valid(snapshot_json)),
  status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','succeeded','failed')),
  error_code TEXT NOT NULL DEFAULT '',
  result_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(result_json)),
  stats_json TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(stats_json)),
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  UNIQUE(actor_id,idempotency_key)
);
CREATE INDEX sandbox_queue ON sandbox_tasks(status,created_at,id);
CREATE INDEX sandbox_expiry ON sandbox_tasks(expires_at);
CREATE TRIGGER sandbox_snapshot_no_update BEFORE UPDATE OF actor_id,dataset_id,idempotency_key,request_hash,request_id,snapshot_json,created_at,expires_at ON sandbox_tasks BEGIN SELECT RAISE(ABORT,'immutable sandbox snapshot'); END;
