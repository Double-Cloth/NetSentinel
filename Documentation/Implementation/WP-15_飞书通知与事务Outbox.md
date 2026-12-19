# WP-15 飞书通知与事务 Outbox

关联 [#23](https://github.com/Double-Cloth/NetSentinel/issues/23)、FR-21 / UC-21、TN-01—08。新增 `0010_notification_outbox.sql`。对已有部署先按 WP-18 备份完整数据卷，再执行已有 `server -migrate` 流程。历史告警继续可查，仅新发布的告警按当前配置创建自动投递。[0018](../../backend/migrations/0018_notification_scope.sql) 为旧配置保留 high、critical 和全部检测类型。

## 配置与接口

服务端环境变量 `NETSENTINEL_NOTIFICATION_KEY` 使用标准 Base64 编码的 32 字节随机密钥。Compose 将宿主机对应环境变量传入 API 容器。生产部署从受控秘密来源注入并备份该密钥，历史配置解密依赖原密钥。未配置密钥时平台正常提供站内功能和投递历史查询，Worker 回收过期发送租约后退出，不再领取新投递，配置写入返回 503。设置 `NETSENTINEL_PUBLIC_ORIGIN` 后，通知正文包含可直接打开的站内告警链接。

以下路径均以 `/api/v1/notifications` 为前缀。写接口沿用同源会话、Origin 和 CSRF 检查。

| 方法与路径 | 权限 | 请求与响应 |
| --- | --- | --- |
| GET `/config` | admin | 当前 `revision`、`enabled`、密钥可用标记和脱敏配置。首次版本为 0。 |
| PUT `/config` | admin | `revision`、`enabled`、可选 `severities`、`detection_types`、`webhook`、`secret` 和 `clear_secret`。空 webhook/secret 保留旧值。`clear_secret: true` 显式删除签名密钥。提交成功创建不可变新版本。 |
| POST `/test` | admin | 当前 `revision` 和 `Idempotency-Key`，返回 202 及投递记录。测试记录没有 `alert_id`。 |
| GET `/deliveries` | 三角色 | 可按 `status`、`alert_id` 筛选，支持 `limit`、`offset`。 |
| GET `/deliveries/{id}/attempts` | 三角色 | 返回尝试序号、起止时间及脱敏失败码，支持 `limit`、`offset`。 |
| POST `/deliveries/{id}/retry` | admin | `row_version`、`reason` 和 `Idempotency-Key`。失败终态可开启新周期，返回 202。`reason` 可用 `remote_recovered`（远端恢复）、`configuration_verified`（配置已核对）或 `operator_recheck`（人工复核）。 |

Webhook 仅接受飞书官方 HTTPS 机器人地址，客户端拒绝重定向。Webhook 和签名密钥通过 AES-GCM 加密，关联数据绑定配置版本。审计记录版本、状态及人工重投理由代码。投递 API 只返回脱敏结果与固定失败码。自动消息包含级别、规则名称与版本、主机、UTC 时间、检测类型与触发计数，以及带告警标识的链接或告警 ID，省略来源 IP、用户名与原文。测试消息列出版本与所选范围。规则名称会发到群内，请勿在其中填写敏感信息。

## 一致性与失败恢复

新告警的证据、任务关联、Outbox 和成功状态一起提交。每个告警和渠道有一条自动记录。重跑复用已有告警和状态，历史配置与消息正文保持固定。停用时暂停新领取，已在发送的尝试可以完成。停用期间的新告警仍可在站内查询。

Worker 在发起网络请求前持久化 30 秒租约和尝试序号，单次请求超时为 5 秒。超时、断连、限流和 5xx 进入有限重试，单周期最多 5 次。失败后分别等待 5、15、45、120 秒，加最多 1 秒抖动。远端明确拒绝配置或签名、或者达到预算时进入 `dead`，状态接口保留脱敏原因。人工重投使用原配置版本，保留总尝试序号和历史，重置周期预算。

常见失败码包括 `TIMEOUT`（请求超时）、`NETWORK_ERROR`（连接失败）、`RATE_LIMITED`（飞书限流）、`REMOTE_UNAVAILABLE`（飞书服务失败）、`SIGNATURE_REJECTED`（签名被拒绝）和 `LEASE_EXPIRED`（发送租约过期，远端接收结果未知）。

进程中断后，过期租约可恢复，旧尝试的迟到结果不能覆盖新尝试。远端接收成功而本地确认前中断时可能重复发送，消息含稳定告警 ID，站内仍只有一条自动投递记录。

配置页显示密钥不可用时，先核对部署密钥与恢复卷是否配套。密钥错误导致当前及历史修订均无法解密时，保留待发队列。若只有某条投递引用的历史修订无法解密，将它单独标为 `dead / CONFIG_UNAVAILABLE`，本次不发送、不增加尝试序号，后续投递可继续。管理员须先恢复原修订可读性，检查既有尝试与远端接收情况，再按当前对象版本人工重投。未恢复时重投返回 503，不能把历史消息改投新地址。

## 验收

- 已执行签名、超时、断连、限流、拒绝、退避、租约过期和迟到结果测试。五次超时进入 `dead`，人工重投后第六个尝试成功并保留旧历史。
- 测试用真实 SQLite 注入 Outbox 写入错误，确认正式告警、证据与任务关联均回滚。同一快照及同一文件代次内的跨批次 Sequence 重跑保持一条自动投递。
- 已执行 HTTP 权限、CSRF、敏感值脱敏、版本冲突、测试发送和手动重投的幂等回归。飞书投递由 Mock 验证，未向真实群发送通知。
- 在 macOS arm64、Go 1.27.4 和 Docker 29.5.2 上验证。独立 Compose 空卷执行迁移与启动，固定 SSH 夹具生成一个数据集、一条站内告警和五条原文证据。部署烟测后已清理测试容器和数据卷。
- [#24](https://github.com/Double-Cloth/NetSentinel/issues/24) 已接入工作台、告警详情与 `/settings/notifications`。三角色可从工作台按失败或等待重试筛选，或从告警详情查看单条告警的记录。管理员可修改配置、发送测试消息和重投失败终态的消息。测试和重投的 202 仅表示受理。发送状态、尝试和下次计划以投递记录为准，见[界面验证](../Testing/WP-16_告警与任务前端验收.md)。

Codex 辅助实现及执行上述测试，人工批准及部署放行在 PR 中记录。
