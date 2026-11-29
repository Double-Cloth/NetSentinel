# 第12周分析模型交付

第12周课程检查点要求类图、状态图、顺序图源文件入库，并建立需求 ID ↔ 用例 ↔ 模型元素追溯。本目录复用 #7 已交付的模型，本轮由 [#66](https://github.com/Double-Cloth/NetSentinel/issues/66) 补齐属性、操作和逐条追溯。需求依据为 [SRS rc.2](../Documentation/Requirements/SRS_v1.0.md) 与[课程原文](../Documentation/Requirement/第04课-项目分析建模讨论.md)。

## 模型导航

| 交付 | 图源与渲染 | 阅读重点 |
| --- | --- | --- |
| 20 张 CRC 卡 | [CRC](crc.md) | 类职责、协作者及需求编号，与类图一一对应 |
| 分析类图 | [PlantUML](analysis-classes.puml) · [SVG](analysis-classes.svg) | 20 类的核心属性、操作、关联与多重性 |
| UC-04 采集活动 | [PlantUML](activity-import.puml) · [SVG](activity-import.svg) | 授权、完整行、半行、无有效事件、存储与事务失败 |
| UC-13 分析活动 | [PlantUML](activity-analysis.puml) · [SVG](activity-analysis.svg) | 快照、幂等、引擎失败、暂存、原子发布 |
| UC-19 处置活动 | [PlantUML](activity-disposition.puml) · [SVG](activity-disposition.svg) | 对象权限、理由、版本冲突、幂等重试与回滚 |
| 任务状态 | [PlantUML](state-task.puml) · [SVG](state-task.svg) | queued → running → committing → succeeded，失败与中断恢复 |
| 告警状态 | [PlantUML](state-alert.puml) · [SVG](state-alert.svg) | open → acknowledged → closed / false_positive，转派、终态及重跑保持 |
| 自动链路顺序 | [PlantUML](sequence-automatic-analysis.puml) · [SVG](sequence-automatic-analysis.svg) | 采集、Worker、独立引擎、SQLite 事务及提交后通知 |
| 用例与部署上下文 | [用例源](use-cases.puml) · [SVG](use-cases.svg)；[部署源](deployment-v01.puml) · [SVG](deployment-v01.svg) | 三角色权限、22 个功能用例、2 个质量场景及网络/持久化边界 |

类属性与操作表达分析职责，类型名为领域概念，不要求实现为同名 Go 方法或逐字段映射到数据库。不可变 Dataset、RuleVersion、Finding、Evidence 的操作仅构造或读取值；发布后禁止修改内容。类图只保留指导设计所需的关键字段，HTTP 全量字段以[交接契约](fixtures/v01-api.ts)为准。`ordinal` 为告警证据展示顺序，原始事件仍以 `event_index` 保持输入顺序。

图中完整规则治理、Distinct、Sequence、人工处置及通知包含后续增量的分析职责，不表示已经实现。v0.1 只在单批次运行固定 R-001；跨批次窗口与历史指纹兼容继续由 #18 跟踪。

## 追溯与验收

[需求追溯矩阵](../Documentation/Requirements/追溯矩阵_v0.md)覆盖 FR-01—22、NFR-01—02 的用例、分析类与适用行为模型。完整分析规约、三个细化用例的异常路径互查见[模型评审单](../Documentation/Implementation/v0.1_分析规约与契约评审.md)，关键技术风险和详细设计见[验证记录](../Documentation/Implementation/WP-03-04_设计验证记录.md)。模型覆盖不替代业务验收。

| 工作包 | 已有真实交付证据 | 状态说明 |
| --- | --- | --- |
| WP-03 / #7 | [PR #60](https://github.com/Double-Cloth/NetSentinel/pull/60)，[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/60#pullrequestreview-6066985847)，[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/45729897774) | 2026-11-26 08:39（北京时间）合并，提交 `416d5f7e8722c2de372bdc59e14df7e43f5b780c`；#7 已关闭，本轮将 Project 自定义工作流状态由 In Review 校正为 Done |
| WP-04 / #8、#9 | [PR #61](https://github.com/Double-Cloth/NetSentinel/pull/61)，[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/61#pullrequestreview-6067099616)，[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/45731845981) | 已合并且两项在 Project 为 Done；#8 正文已记录项目方决定将四方确认及可独立实施默认通过，未据此补造四方签字 |
| 本轮补充 / #66 | 属性与操作、24 条模型追溯、校验脚本和 CI | 提交 PR 后进入 In Review，其他成员真实批准、CI 通过及合并后才进入 Done |

以上 Review 是仓库中的实际成员评审，不代表课堂组间互查。尚无课堂互查记录时保留该事实，本轮 AI 不代填参与者或评语。

## 可复现校验

在仓库根目录执行以下命令，仅使用 Python 标准库；CI 的“仓库与文档检查”执行相同校验。

```sh
python models/check_models.py
npx --yes markdownlint-cli2@0.24.0
```

校验覆盖 24 条需求的唯一性与同号用例、类定义与 CRC 一致性、每类属性和操作、追溯引用与 SVG 有效性、关键状态集合。它只验证结构和引用，业务语义仍按评审单人工核对；PlantUML 语法通过实际渲染复核。

本轮使用 PlantUML 1.2025.10（与原渲染版本一致）重新生成类图。工具放在仓库外，不加入产品依赖。准备该版本 JAR 后，在根目录执行：

```sh
java "-Djava.awt.headless=true" -jar /path/to/plantuml-1.2025.10.jar -charset UTF-8 -tsvg models/analysis-classes.puml
```

## 本轮验证与 AI 辅助

2026-11-29 在 Windows amd64、Python 3.13.15、OpenJDK 25.0.4 上完成以下检查，CI 链接另记录在本轮 PR。

| 检查 | 实际结果 |
| --- | --- |
| `python models/check_models.py`（本地加 `-X utf8`） | 20 个分析类及 CRC、24 条需求、9 组图源/SVG 通过 |
| 临时副本故障注入 | 缺少属性、操作、CRC 错配、不存在的类、重复需求、错误用例号、丢失图源引用、缺少关键行为映射、损坏 SVG、未知状态等 10 项均被拒绝；仓库原文件不受影响 |
| PlantUML 1.2025.10 `-failfast2 -tsvg` / `-tpng` | 类图重新渲染成功；检查 PNG 的中文、属性/操作分隔、多重性与边界，无裁切 |
| `npx --yes markdownlint-cli2@0.24.0` | 33 个 Markdown 文件，0 问题 |
| 本轮文档本地链接与 `git diff --check` | 通过 |

Codex 辅助核对课程、Issue、Project 和已合并评审，补充模型、追溯及校验。未进行新的真人访谈、课堂互查或人工批准；本轮修改由其他成员在 PR 中独立审核。没有修改 Go/Web 运行时代码、规则语义、依赖或迁移，业务全链路仍按原工作包验收。
