-- 与待处置查询共用状态条件。按规则、严重性过滤后可直接按触发顺序分页。
CREATE INDEX alerts_active_rule_time ON alerts(rule_id,severity,trigger_time_us DESC,id)
WHERE status IN ('open','acknowledged');
