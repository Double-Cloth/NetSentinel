CREATE TABLE dataset_deletions (
  dataset_id TEXT PRIMARY KEY NOT NULL REFERENCES datasets(id),
  deleted_at INTEGER NOT NULL
);

CREATE VIEW active_datasets AS
SELECT * FROM datasets WHERE NOT EXISTS (
  SELECT 1 FROM dataset_deletions WHERE dataset_id = datasets.id
);
