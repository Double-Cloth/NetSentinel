CREATE TABLE investigations (
  id TEXT PRIMARY KEY,
  alert_id TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
  actor_id TEXT NOT NULL REFERENCES users(id),
  goal TEXT NOT NULL CHECK(goal IN ('explain','related')),
  request_key TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','inconclusive','failed','cancelled')),
  reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  finished_at INTEGER,
  record_json TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(record_json)),
  UNIQUE(actor_id,request_key)
);
CREATE INDEX investigations_alert ON investigations(alert_id,created_at DESC,id);
CREATE INDEX investigations_queue ON investigations(status,created_at,id);
CREATE TABLE investigation_cancellations (
  actor_id TEXT NOT NULL REFERENCES users(id),
  request_key TEXT NOT NULL,
  run_id TEXT NOT NULL REFERENCES investigations(id) ON DELETE CASCADE,
  PRIMARY KEY(actor_id,request_key)
);
