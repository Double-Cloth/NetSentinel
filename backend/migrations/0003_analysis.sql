CREATE TABLE rule_versions (
  rule_id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK(version > 0),
  spec_json TEXT NOT NULL CHECK(json_valid(spec_json)),
  spec_hash TEXT NOT NULL CHECK(length(spec_hash) = 64),
  engine_semantics_version TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY(rule_id, version)
);
CREATE TRIGGER rule_versions_no_update BEFORE UPDATE ON rule_versions BEGIN SELECT RAISE(ABORT,'immutable rule'); END;
CREATE TRIGGER rule_versions_no_delete BEFORE DELETE ON rule_versions BEGIN SELECT RAISE(ABORT,'immutable rule'); END;

CREATE TABLE analysis_tasks (
  id TEXT PRIMARY KEY,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  created_by TEXT REFERENCES users(id),
  origin TEXT NOT NULL CHECK(origin IN ('automatic','manual','rerun')),
  created_at INTEGER NOT NULL,
  request_id TEXT NOT NULL,
  snapshot_json TEXT NOT NULL CHECK(json_valid(snapshot_json)),
  snapshot_hash TEXT NOT NULL CHECK(length(snapshot_hash) = 64),
  total_events INTEGER NOT NULL CHECK(total_events > 0),
  processed_events INTEGER NOT NULL DEFAULT 0 CHECK(processed_events >= 0 AND processed_events <= total_events),
  status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','committing','succeeded','failed')),
  phase TEXT NOT NULL DEFAULT 'queued',
  error_code TEXT NOT NULL DEFAULT '',
  new_alerts INTEGER NOT NULL DEFAULT 0 CHECK(new_alerts >= 0),
  reused_alerts INTEGER NOT NULL DEFAULT 0 CHECK(reused_alerts >= 0),
  stats_json TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(stats_json)),
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  CHECK((status IN ('succeeded','failed') AND finished_at > 0) OR (status NOT IN ('succeeded','failed') AND finished_at = 0))
);
CREATE INDEX analysis_queue ON analysis_tasks(status,created_at,id);
CREATE TRIGGER task_snapshot_no_update BEFORE UPDATE OF dataset_id,created_by,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events ON analysis_tasks BEGIN SELECT RAISE(ABORT,'immutable snapshot'); END;

CREATE TABLE analysis_intents (
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  rule_set_hash TEXT NOT NULL,
  task_id TEXT NOT NULL UNIQUE REFERENCES analysis_tasks(id),
  PRIMARY KEY(dataset_id,rule_set_hash)
);
CREATE TABLE idempotency_records (
  actor_id TEXT NOT NULL REFERENCES users(id),
  operation TEXT NOT NULL,
  key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  resource_id TEXT NOT NULL REFERENCES analysis_tasks(id),
  PRIMARY KEY(actor_id,operation,key)
);
CREATE TABLE task_findings (
  task_id TEXT NOT NULL REFERENCES analysis_tasks(id),
  fingerprint TEXT NOT NULL,
  result_digest TEXT NOT NULL,
  payload_json TEXT NOT NULL CHECK(json_valid(payload_json)),
  PRIMARY KEY(task_id,fingerprint)
);
CREATE TABLE alerts (
  id TEXT PRIMARY KEY,
  fingerprint TEXT NOT NULL UNIQUE,
  result_digest TEXT NOT NULL,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  rule_id TEXT NOT NULL,
  rule_version INTEGER NOT NULL,
  severity TEXT NOT NULL CHECK(severity IN ('low','medium','high','critical')),
  trigger_time_us INTEGER NOT NULL,
  payload_json TEXT NOT NULL CHECK(json_valid(payload_json)),
  status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','acknowledged','closed','false_positive')),
  assignee_id TEXT REFERENCES users(id),
  row_version INTEGER NOT NULL DEFAULT 1 CHECK(row_version > 0),
  created_at INTEGER NOT NULL,
  FOREIGN KEY(rule_id,rule_version) REFERENCES rule_versions(rule_id,version)
);
CREATE INDEX alerts_time ON alerts(trigger_time_us DESC,id);
CREATE TRIGGER alerts_payload_no_update BEFORE UPDATE OF fingerprint,result_digest,dataset_id,rule_id,rule_version,severity,trigger_time_us,payload_json,created_at ON alerts BEGIN SELECT RAISE(ABORT,'immutable finding'); END;
CREATE TRIGGER alerts_no_delete BEFORE DELETE ON alerts BEGIN SELECT RAISE(ABORT,'immutable alert'); END;
CREATE TABLE alert_evidence (
  alert_id TEXT NOT NULL REFERENCES alerts(id),
  ordinal INTEGER NOT NULL CHECK(ordinal > 0),
  event_id TEXT NOT NULL REFERENCES events(id),
  stage_id TEXT NOT NULL,
  PRIMARY KEY(alert_id,ordinal),
  UNIQUE(alert_id,event_id)
);
CREATE TRIGGER alert_evidence_no_update BEFORE UPDATE ON alert_evidence BEGIN SELECT RAISE(ABORT,'immutable evidence'); END;
CREATE TRIGGER alert_evidence_no_delete BEFORE DELETE ON alert_evidence BEGIN SELECT RAISE(ABORT,'immutable evidence'); END;
CREATE TABLE task_alerts (
  task_id TEXT NOT NULL REFERENCES analysis_tasks(id),
  alert_id TEXT NOT NULL REFERENCES alerts(id),
  is_new INTEGER NOT NULL CHECK(is_new IN (0,1)),
  PRIMARY KEY(task_id,alert_id)
);
CREATE TRIGGER task_alerts_no_update BEFORE UPDATE ON task_alerts BEGIN SELECT RAISE(ABORT,'immutable result'); END;
CREATE TRIGGER task_alerts_no_delete BEFORE DELETE ON task_alerts BEGIN SELECT RAISE(ABORT,'immutable result'); END;
