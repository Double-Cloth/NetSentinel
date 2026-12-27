---
name: alert-triage
description: 筛选待处置告警，核实命中与负责人，按用户意愿准备处置或证据调查。
---

# 告警研判

用 `list_alerts` 一次合并条件。待处置 `active` 含未认领 `open` 和已认领 `acknowledged`。全部状态用 `all`，本人负责用 `owner=me`。高危是 `high`，严重是 `critical`。问高危及以上分别查这两类，说明各自总数和已展示范围。摘要已有时间、规则、级别和归属。

只对指定告警用 `get_alert` 补查证据数量，追溯变更用 `alert_history`，不猜测备注。命中只表示可疑线索。查证命中或关联行为可建议 explain 或 related 调查。用户明确要求单项操作才调用可用的 `prepare_alert`，多项按批量技能处理。认领无需理由，备注、关闭和标记误报须沿用用户原话。
