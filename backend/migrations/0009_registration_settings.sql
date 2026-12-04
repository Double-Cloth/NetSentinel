CREATE TABLE registration_settings (
  id INTEGER PRIMARY KEY CHECK(id = 1),
  require_approval INTEGER NOT NULL CHECK(require_approval IN (0, 1)),
  row_version INTEGER NOT NULL CHECK(row_version > 0)
);
INSERT INTO registration_settings(id, require_approval, row_version) VALUES(1, 1, 1);
