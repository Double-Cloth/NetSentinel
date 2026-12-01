ALTER TABLE count_drafts RENAME TO rule_drafts;
ALTER TABLE rule_versions ADD COLUMN published_by TEXT REFERENCES users(id);
ALTER TABLE rule_versions ADD COLUMN draft_revision INTEGER CHECK(draft_revision > 0);
CREATE UNIQUE INDEX rule_versions_draft_revision ON rule_versions(rule_id,draft_revision)
  WHERE draft_revision IS NOT NULL;

CREATE TABLE rule_states (
  rule_id TEXT PRIMARY KEY,
  latest_version INTEGER NOT NULL CHECK(latest_version > 0),
  enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
  row_version INTEGER NOT NULL CHECK(row_version > 0),
  FOREIGN KEY(rule_id,latest_version) REFERENCES rule_versions(rule_id,version)
);
INSERT INTO rule_states(rule_id,latest_version,enabled,row_version)
  SELECT rule_id,MAX(version),1,1 FROM rule_versions GROUP BY rule_id;
CREATE TRIGGER rule_versions_publish AFTER INSERT ON rule_versions BEGIN
  INSERT INTO rule_states(rule_id,latest_version,enabled,row_version) VALUES(NEW.rule_id,NEW.version,1,1)
    ON CONFLICT(rule_id) DO UPDATE SET latest_version=excluded.latest_version,row_version=row_version+1;
END;
