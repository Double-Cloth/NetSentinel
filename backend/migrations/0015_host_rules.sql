-- 空数组表示明确停用全部规则，未配置的主机继续沿用升级前的选择。
CREATE TABLE host_rules (
  source_host TEXT NOT NULL,
  source TEXT NOT NULL CHECK(source IN ('ssh','nginx')),
  rule_ids TEXT NOT NULL CHECK(json_type(rule_ids)='array'),
  row_version INTEGER NOT NULL CHECK(row_version>0),
  PRIMARY KEY(source_host,source)
);
CREATE INDEX datasets_host_format ON datasets(source_host,format);
