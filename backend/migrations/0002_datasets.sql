CREATE TABLE datasets (
  id TEXT PRIMARY KEY,
  digest TEXT NOT NULL UNIQUE CHECK(length(digest) = 64),
  format TEXT NOT NULL CHECK(format IN ('ssh_rfc3339', 'ssh_rfc3164', 'nginx_combined', 'nginx_json_v1')),
  source_host TEXT NOT NULL,
  parser_version TEXT NOT NULL,
  year INTEGER NOT NULL,
  timezone TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('ready', 'failed')),
  total_lines INTEGER NOT NULL CHECK(total_lines >= 0),
  valid_lines INTEGER NOT NULL CHECK(valid_lines >= 0),
  ignored_lines INTEGER NOT NULL CHECK(ignored_lines >= 0),
  error_lines INTEGER NOT NULL CHECK(error_lines >= 0),
  created_at INTEGER NOT NULL,
  CHECK(total_lines = valid_lines + ignored_lines + error_lines),
  CHECK((status = 'ready' AND valid_lines > 0) OR (status = 'failed' AND valid_lines = 0))
);
CREATE INDEX datasets_created ON datasets(created_at DESC, id);

CREATE TABLE source_files (
  id TEXT PRIMARY KEY,
  dataset_id TEXT NOT NULL UNIQUE REFERENCES datasets(id),
  storage_name TEXT NOT NULL UNIQUE,
  raw_hash TEXT NOT NULL CHECK(length(raw_hash) = 64),
  byte_size INTEGER NOT NULL CHECK(byte_size >= 0)
);

CREATE TABLE raw_lines (
  file_id TEXT NOT NULL REFERENCES source_files(id),
  line_no INTEGER NOT NULL CHECK(line_no > 0),
  byte_offset INTEGER NOT NULL CHECK(byte_offset >= 0),
  byte_length INTEGER NOT NULL CHECK(byte_length > 0 AND byte_length <= 65536),
  raw_hash TEXT NOT NULL CHECK(length(raw_hash) = 64),
  classification TEXT NOT NULL CHECK(classification IN ('event', 'ignored', 'error')),
  code TEXT NOT NULL,
  PRIMARY KEY(file_id, line_no)
);

CREATE TABLE events (
  id TEXT PRIMARY KEY,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  event_index INTEGER NOT NULL CHECK(event_index > 0),
  event_time_us INTEGER NOT NULL,
  source TEXT NOT NULL CHECK(source IN ('ssh', 'nginx')),
  src_ip TEXT NOT NULL,
  username TEXT NOT NULL,
  file_id TEXT NOT NULL,
  line_no INTEGER NOT NULL,
  event_json TEXT NOT NULL CHECK(json_valid(event_json)),
  UNIQUE(dataset_id, event_index),
  UNIQUE(file_id, line_no),
  FOREIGN KEY(file_id, line_no) REFERENCES raw_lines(file_id, line_no)
);
CREATE INDEX events_time ON events(dataset_id, event_time_us, event_index);

-- 已发布的输入只能读取，后续能力通过关联记录扩展。
CREATE TRIGGER datasets_no_update BEFORE UPDATE ON datasets BEGIN SELECT RAISE(ABORT, 'immutable dataset'); END;
CREATE TRIGGER datasets_no_delete BEFORE DELETE ON datasets BEGIN SELECT RAISE(ABORT, 'immutable dataset'); END;
CREATE TRIGGER source_files_no_update BEFORE UPDATE ON source_files BEGIN SELECT RAISE(ABORT, 'immutable file'); END;
CREATE TRIGGER source_files_no_delete BEFORE DELETE ON source_files BEGIN SELECT RAISE(ABORT, 'immutable file'); END;
CREATE TRIGGER raw_lines_no_update BEFORE UPDATE ON raw_lines BEGIN SELECT RAISE(ABORT, 'immutable line'); END;
CREATE TRIGGER raw_lines_no_delete BEFORE DELETE ON raw_lines BEGIN SELECT RAISE(ABORT, 'immutable line'); END;
CREATE TRIGGER events_no_update BEFORE UPDATE ON events BEGIN SELECT RAISE(ABORT, 'immutable event'); END;
CREATE TRIGGER events_no_delete BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT, 'immutable event'); END;
