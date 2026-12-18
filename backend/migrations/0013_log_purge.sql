-- 全量清除命令只在单条 INSERT 内存在。常规写入仍受原有不可变约束保护。
CREATE TABLE log_purge_commands (
  audit_id TEXT PRIMARY KEY NOT NULL REFERENCES audit_logs(id)
);

DROP TRIGGER datasets_no_delete;
CREATE TRIGGER datasets_no_delete BEFORE DELETE ON datasets
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable dataset'); END;

DROP TRIGGER source_files_no_delete;
CREATE TRIGGER source_files_no_delete BEFORE DELETE ON source_files
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable file'); END;

DROP TRIGGER raw_lines_no_delete;
CREATE TRIGGER raw_lines_no_delete BEFORE DELETE ON raw_lines
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable line'); END;

DROP TRIGGER events_no_delete;
CREATE TRIGGER events_no_delete BEFORE DELETE ON events
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable event'); END;

DROP TRIGGER alerts_no_delete;
CREATE TRIGGER alerts_no_delete BEFORE DELETE ON alerts
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable alert'); END;

DROP TRIGGER alert_evidence_no_delete;
CREATE TRIGGER alert_evidence_no_delete BEFORE DELETE ON alert_evidence
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable evidence'); END;

DROP TRIGGER task_alerts_no_delete;
CREATE TRIGGER task_alerts_no_delete BEFORE DELETE ON task_alerts
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable result'); END;

DROP TRIGGER alert_actions_no_delete;
CREATE TRIGGER alert_actions_no_delete BEFORE DELETE ON alert_actions
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable alert action'); END;

DROP TRIGGER collection_batches_no_delete;
CREATE TRIGGER collection_batches_no_delete BEFORE DELETE ON collection_batches
WHEN NOT EXISTS (SELECT 1 FROM log_purge_commands)
BEGIN SELECT RAISE(ABORT, 'immutable batch'); END;

-- 按外键依赖顺序清除。保留独立的飞书测试、主机配置、采集断点和轮转代次。
CREATE TRIGGER purge_log_data AFTER INSERT ON log_purge_commands
BEGIN
  SELECT RAISE(ABORT, 'missing admin purge audit') WHERE NOT EXISTS (
    SELECT 1 FROM audit_logs a JOIN users u ON u.id=a.actor_id
    WHERE a.id=NEW.audit_id AND a.action='dataset.purge' AND a.result='success'
      AND u.enabled=1 AND u.role='admin'
  );
  DELETE FROM notification_commands WHERE delivery_id IN (SELECT id FROM notification_deliveries WHERE alert_id IS NOT NULL);
  DELETE FROM notification_attempts WHERE delivery_id IN (SELECT id FROM notification_deliveries WHERE alert_id IS NOT NULL);
  DELETE FROM notification_deliveries WHERE alert_id IS NOT NULL;
  DELETE FROM alert_actions;
  DELETE FROM alert_evidence;
  DELETE FROM task_alerts;
  DELETE FROM alerts;
  DELETE FROM task_findings;
  DELETE FROM idempotency_records;
  DELETE FROM analysis_intents;
  DELETE FROM analysis_tasks;
  DELETE FROM sandbox_tasks;
  DELETE FROM collection_requests WHERE operation LIKE 'retry/%' OR operation LIKE 'test/%';
  DELETE FROM collection_attempts;
  DELETE FROM collection_batches;
  DELETE FROM dataset_deletions;
  DELETE FROM events;
  DELETE FROM raw_lines;
  DELETE FROM source_files;
  DELETE FROM datasets;
  DELETE FROM log_purge_commands WHERE audit_id=NEW.audit_id;
END;
