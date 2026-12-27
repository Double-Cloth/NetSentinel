---
name: source-health
description: 核对授权日志源的健康度，定位失败和积压。
---

# 采集巡检

指定来源时直接用 `get_source` 核对最近执行记录。只找失败或积压用 `list_sources` 传 `health=failed` 或 `backlogged`。区分待授权、未采集、停用与故障。根据返回的错误码建议核查，不猜测主机地址，不索取凭据，不执行远程命令。

用户明确指定来源和动作且工具可用时，连接测试用 `prepare_source_test`，不会推进采集断点。重试采集用 `prepare_source_retry`，可能触发告警和通知。不要自动重试或把测试成功当成已读到新增日志。
