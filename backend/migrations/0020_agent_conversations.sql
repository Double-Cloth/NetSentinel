-- 对话只允许原账号在相同角色下继续。列表不读取问答正文。
CREATE TABLE agent_conversations (
  id TEXT PRIMARY KEY,
  actor_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK(role IN ('admin','analyst','auditor')),
  title TEXT NOT NULL CHECK(length(title) BETWEEN 1 AND 48),
  entries_json TEXT NOT NULL CHECK(json_valid(entries_json) AND json_array_length(entries_json) BETWEEN 1 AND 30),
  row_version INTEGER NOT NULL CHECK(row_version > 0),
  updated_at INTEGER NOT NULL
);
CREATE INDEX agent_conversations_actor ON agent_conversations(actor_id,role,updated_at DESC,id);

CREATE TRIGGER purge_agent_conversations BEFORE INSERT ON log_purge_commands
BEGIN
  DELETE FROM agent_conversations;
END;
