CREATE TABLE notification_configs (
  revision INTEGER PRIMARY KEY CHECK(revision > 0),
  enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
  sealed BLOB NOT NULL,
  has_webhook INTEGER NOT NULL CHECK(has_webhook IN (0,1)),
  has_secret INTEGER NOT NULL CHECK(has_secret IN (0,1)),
  public_origin TEXT NOT NULL,
  CHECK(enabled = 0 OR has_webhook = 1)
);

CREATE TABLE notification_deliveries (
  id TEXT PRIMARY KEY,
  alert_id TEXT REFERENCES alerts(id),
  channel TEXT NOT NULL DEFAULT 'feishu' CHECK(channel = 'feishu'),
  config_revision INTEGER NOT NULL REFERENCES notification_configs(revision),
  message TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','sending','sent','retry_wait','dead')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
  cycle_attempts INTEGER NOT NULL DEFAULT 0 CHECK(cycle_attempts BETWEEN 0 AND 5 AND cycle_attempts <= attempts),
  next_at INTEGER,
  lease_until INTEGER,
  error_code TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  row_version INTEGER NOT NULL DEFAULT 1 CHECK(row_version > 0),
  UNIQUE(alert_id, channel),
  CHECK((status = 'sending') = (lease_until IS NOT NULL)),
  CHECK((status IN ('pending','retry_wait')) = (next_at IS NOT NULL))
);

CREATE INDEX notification_due ON notification_deliveries(next_at, created_at, id)
  WHERE status IN ('pending','retry_wait');
CREATE INDEX notification_leases ON notification_deliveries(lease_until) WHERE status = 'sending';
CREATE INDEX notification_latest ON notification_deliveries(created_at DESC, id);

CREATE TABLE notification_attempts (
  delivery_id TEXT NOT NULL REFERENCES notification_deliveries(id),
  attempt_no INTEGER NOT NULL CHECK(attempt_no > 0),
  started_at INTEGER NOT NULL,
  finished_at INTEGER,
  error_code TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(delivery_id, attempt_no)
);

CREATE TABLE notification_commands (
  actor_id TEXT NOT NULL REFERENCES users(id),
  operation TEXT NOT NULL CHECK(operation IN ('test','retry')),
  key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  delivery_id TEXT NOT NULL REFERENCES notification_deliveries(id),
  PRIMARY KEY(actor_id, operation, key)
);
