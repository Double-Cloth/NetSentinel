ALTER TABLE notification_configs ADD COLUMN severities TEXT NOT NULL
  DEFAULT '["critical","high"]' CHECK(json_type(severities)='array');
ALTER TABLE notification_configs ADD COLUMN detection_types TEXT NOT NULL
  DEFAULT '["count","distinct","sequence"]' CHECK(json_type(detection_types)='array');
