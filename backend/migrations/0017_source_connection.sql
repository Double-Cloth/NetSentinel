-- 旧来源继续使用部署清单。表单只保存连接参数及密钥文件名。
ALTER TABLE log_sources ADD COLUMN connection_json TEXT CHECK(connection_json IS NULL OR json_valid(connection_json));
