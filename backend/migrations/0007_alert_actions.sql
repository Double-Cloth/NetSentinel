CREATE TABLE alert_actions (
  id TEXT PRIMARY KEY,
  alert_id TEXT NOT NULL REFERENCES alerts(id),
  actor_id TEXT NOT NULL REFERENCES users(id),
  operation TEXT NOT NULL CHECK(operation IN ('claim','assign','actions')),
  idempotency_key TEXT NOT NULL,
  request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
  request_id TEXT NOT NULL,
  action TEXT NOT NULL CHECK(action IN ('claim','assign','comment','close','false_positive')),
  from_status TEXT NOT NULL CHECK(from_status IN ('open','acknowledged','closed','false_positive')),
  to_status TEXT NOT NULL CHECK(to_status IN ('open','acknowledged','closed','false_positive')),
  from_assignee_id TEXT REFERENCES users(id),
  to_assignee_id TEXT REFERENCES users(id),
  from_row_version INTEGER NOT NULL CHECK(from_row_version>0),
  row_version INTEGER NOT NULL CHECK(row_version=from_row_version+1),
  reason TEXT NOT NULL CHECK(length(reason)<=2000 AND (action='claim' OR length(reason)>0)),
  created_at INTEGER NOT NULL,
  UNIQUE(actor_id,operation,idempotency_key),
  UNIQUE(alert_id,row_version)
);
CREATE INDEX alert_actions_history ON alert_actions(alert_id,row_version DESC);
CREATE INDEX alerts_assignee_time ON alerts(assignee_id,trigger_time_us DESC,id);
CREATE TRIGGER alert_actions_no_update BEFORE UPDATE ON alert_actions BEGIN SELECT RAISE(ABORT,'immutable alert action'); END;
CREATE TRIGGER alert_actions_no_delete BEFORE DELETE ON alert_actions BEGIN SELECT RAISE(ABORT,'immutable alert action'); END;
