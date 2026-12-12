# ADR-005 告警指纹与事务 Outbox

2026-12-12 按 `c63a54b` 补录，待评审。关联 WP-04/11/15、FR-15/17/19/21、NFR-02。

## 决策与理由

一次分析可能在产生部分 Finding 后超限，也可能在写入最后一条证据时失败。正式结果必须整批可见，重跑应保留原来的处置记录。将检测暂存、正式发布和外部投递分开处理。

1. **确定结果身份。** [Finding.Seal](../../engine/finding/finding.go) 对 `finding-v1`、逻辑输入 ID、规则 ID、规则版本、规则摘要、语义版本、分组值、触发事件 ID 组成的规范数组计算 SHA-256 指纹。再保留指纹、清空 `result_digest`，对完整 Finding 计算结果摘要。任务 ID 不参与指纹，重跑可以指向原告警。
2. **按任务暂存。** [分析 Worker](../../backend/internal/analysis/worker.go) 将结果写入 `task_findings`。运行失败时正式查询看不到部分结果，失败任务可能仍有暂存行。启动恢复只清理中断的 `running` 或 `committing` 任务的暂存行，保留 `queued` 任务。
3. **一次发布。** [发布事务](../../backend/internal/analysis/publication.go)核验任务状态、暂存数量、指纹和结果摘要。前缀回放只发布本批次触发的结果。新告警写入有序证据并检查引用范围和数量。已存在且摘要相同的告警只新增任务关联，保留负责人、状态、历史和证据。摘要冲突导致整批回滚，错误码为 `RESULT_INCONSISTENT`。成功事务还提交统计、成功审计和任务终态，并删除本任务暂存行。
4. **提交后投递。** 发布事务内，仅当最新通知配置已启用且新告警为 `high` 或 `critical`，才[写入投递意图](../../backend/internal/notify/outbox.go)，固定消息和配置版本。`UNIQUE(alert_id, channel)` 约束每条告警每个渠道至多一条自动投递记录。入队写入失败使发布回滚，事务提交后的网络故障则只影响投递。

## 备选方案与复核

逐条发布会暴露未完成任务的结果。事务中直接发送会延长锁等待，回滚也无法撤回外部消息。提交后仅靠内存队列又可能在进程中断时丢失发送意图。选择持久化 Outbox 的代价是多一次异步处理，还要管理投递历史和失败暂存占用。

[投递 Worker](../../backend/internal/notify/worker.go) 按租约领取，网络发送在事务外完成，每轮至多尝试五次。远端已接收但本地未确认时仍可能重复发送，消息附稳定告警 ID。若将来要求接收端去重，需要接收端共同支持幂等标识。终止重试和人工重投见 [WP-15](../Implementation/WP-15_飞书通知与事务Outbox.md)。

用 [TestPartialEngineRunDoesNotPublish](../../backend/internal/analysis/service_test.go) 核对部分输出隔离，用 [TestOutboxPublicationRollbackAndReplay](../../backend/internal/analysis/outbox_test.go) 核对入队失败整批回滚、恢复重跑与再次重跑不重复入队，用 [TestLeaseRecoveryFencesOldCompletion](../../backend/internal/notify/worker_test.go) 核对过期尝试不能覆盖后续状态。
