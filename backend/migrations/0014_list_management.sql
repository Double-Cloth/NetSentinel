-- 显示名称独立于不可变输入，清除日志时跟随数据集清除。
CREATE TABLE dataset_labels (
  dataset_id TEXT PRIMARY KEY REFERENCES datasets(id) ON DELETE CASCADE,
  display_name TEXT NOT NULL,
  row_version INTEGER NOT NULL CHECK(row_version > 0)
);
ALTER TABLE analysis_tasks ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE analysis_tasks ADD COLUMN row_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE analysis_tasks ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1));
-- 保留已发布版本、任务引用以及草稿的修订序列。
ALTER TABLE rule_states ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1));
ALTER TABLE rule_drafts ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1));
