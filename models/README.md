# NetSentinel 分析与设计模型

## 第 15 周详细设计

[当前部署图](deployment-v1.svg) · [PlantUML 图源](deployment-v1.puml) · [详细设计规约](../Documentation/Design/详细设计规约_v1.md) · [渲染与验证](../Documentation/Design/第15周设计评审.md)

从本机浏览器沿 Web 同源代理进入单实例 API，核对迁移顺序、持久化卷、只读授权目录及 SFTP 和飞书两条可选出站路径。下方的 v0.1 部署提案仅供历史对照。

## 第 14 周概要设计

按[概要设计规约](../Documentation/Design/概要设计规约_v1.md)和[数据库设计](../Documentation/Design/数据库设计_v1.md)阅读下面五张图。历史部署图保留 v0.1 提案时的范围。

| 视图 | 图源与渲染 | 阅读重点 |
| --- | --- | --- |
| 系统架构 | [PlantUML](architecture-v1.puml) · [SVG](architecture-v1.svg) | 单实例 Go 进程、独立引擎、网络与存储边界 |
| 账号与审计 | [PlantUML](er-identity.puml) · [SVG](er-identity.svg) | 会话、注册设置、全量清除命令及迁移记录 |
| 采集与数据集 | [PlantUML](er-collection.puml) · [SVG](er-collection.svg) | 来源、尝试、断点、行与事件 |
| 规则与分析 | [PlantUML](er-analysis.puml) · [SVG](er-analysis.svg) | 发布版本、任务、意图、暂存和沙箱 |
| 告警与通知 | [PlantUML](er-alerts.puml) · [SVG](er-alerts.svg) | 证据、处置、投递和尝试 |
| 告警调查与工作台助手 | [PlantUML](er-investigations.puml) · [SVG](er-investigations.svg) | 调查记录、取消幂等和按账号及角色隔离的对话 |

根目录运行 `python models/check_models.py` 时会在内存 SQLite 执行所有迁移。每张业务表在一张图中用 `entity 表名 {` 定义一次，其他图仅声明引用。键行用 `PK`、`FK`、`UK` 标记，复合列按 SQL 顺序用逗号加空格分隔。检查覆盖主键、外键列及无条件唯一键，仓储创建的 `schema_migrations` 只检查声明。关系线、引用目标、可空性、部分索引及业务语义仍需对照迁移评审。渲染命令见[本周验证记录](../Documentation/Design/第14周设计评审.md)。

## 第 13 周需求分析

第 13 周定稿作业见[需求分析规约与正式评审记录](../Documentation/Requirements/需求分析规约_v1.md)和[追溯矩阵 v1](../Documentation/Requirements/追溯矩阵_v1.md)。历史的第 12 周复核和验证记录保留在下方。

第 16 周将[测试用例库](../Documentation/Testing/第16周测试用例库与回归.md)纳入同一校验。SRS 和用例库各自的表格首列须完整列出 24 组需求与用例编号，遗漏、重复和映射错位都会失败。测试能否通过仍由相应模块的实际执行结果判定。

第12周课程检查点要求类图、状态图、顺序图源文件入库，并建立需求 ID ↔ 用例 ↔ 模型元素追溯。本目录复用 #7 已交付的模型，[#66](https://github.com/Double-Cloth/NetSentinel/issues/66) 已补齐属性、操作和逐条追溯；复核补充由 [#68](https://github.com/Double-Cloth/NetSentinel/issues/68) 跟踪。需求依据为 [SRS rc.2](../Documentation/Requirements/SRS_v1.0.md) 与[课程原文](../Documentation/CourseMaterials/第04课-项目分析建模讨论.md)。

## 模型导航

| 交付 | 图源与渲染 | 阅读重点 |
| --- | --- | --- |
| 21 张 CRC 卡 | [CRC](crc.md) | 类职责、协作者及需求编号，与类图一一对应 |
| 分析类图 | [PlantUML](analysis-classes.puml) · [SVG](analysis-classes.svg) | 21 类的核心属性、操作、关联与多重性 |
| UC-04 采集活动 | [PlantUML](activity-import.puml) · [SVG](activity-import.svg) | 授权、完整行、半行、无有效事件、存储与事务失败 |
| UC-13 分析活动 | [PlantUML](activity-analysis.puml) · [SVG](activity-analysis.svg) | 快照、幂等、引擎失败、暂存、原子发布 |
| UC-19 处置活动 | [PlantUML](activity-disposition.puml) · [SVG](activity-disposition.svg) | 对象权限、理由、版本冲突、幂等重试与回滚 |
| 任务状态 | [PlantUML](state-task.puml) · [SVG](state-task.svg) | queued → running → committing → succeeded，失败与中断恢复 |
| 告警状态 | [PlantUML](state-alert.puml) · [SVG](state-alert.svg) | open → acknowledged → closed / false_positive，转派、终态及重跑保持 |
| 自动链路顺序 | [PlantUML](sequence-automatic-analysis.puml) · [SVG](sequence-automatic-analysis.svg) | 采集、Worker、独立引擎、SQLite 事务及提交后通知 |
| UC-13 手动复核顺序 | [PlantUML](sequence-manual-analysis.puml) · [SVG](sequence-manual-analysis.svg) | Web/API 认证、幂等受理、Worker、Engine、Repository、Outbox 与失败回滚 |
| 用例与部署上下文 | [用例源](use-cases.puml) · [SVG](use-cases.svg)；[部署源](deployment-v01.puml) · [SVG](deployment-v01.svg) | 三角色权限、访客注册、22 个功能用例、2 个质量场景及网络/持久化边界 |

类属性与操作表达分析职责，类型名为领域概念，不要求实现为同名 Go 方法或逐字段映射到数据库。不可变 Dataset、RuleVersion、Finding、Evidence 的操作仅构造或读取值，发布后禁止修改内容。类图只保留指导设计所需的关键字段。当前 HTTP 接口见[契约 v1](../Documentation/Design/API契约_v1.md)，[早期交接夹具](fixtures/v01-api.ts)保留原有范围。`ordinal` 为告警证据展示顺序，原始事件仍以 `event_index` 保持输入顺序。

图中完整规则治理、Distinct、Sequence、人工处置及通知包含后续增量的分析职责，不表示已经实现。v0.1 只在单批次运行固定 R-001；跨批次窗口与历史指纹兼容继续由 #18 跟踪。

## 追溯与验收

[需求追溯矩阵 v1](../Documentation/Requirements/追溯矩阵_v1.md)覆盖 FR-01—22、NFR-01—02 的用例、分析类与适用行为模型，也可由类回查需求。三个细化用例的异常路径及交接契约见[历史模型评审单](../Documentation/Implementation/v0.1_分析规约与契约评审.md)，关键技术风险和详细设计见[验证记录](../Documentation/Implementation/WP-03-04_设计验证记录.md)。

| 工作包 | 已有真实交付证据 | 状态说明 |
| --- | --- | --- |
| WP-03 / #7 | [PR #60](https://github.com/Double-Cloth/NetSentinel/pull/60)，[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/60#pullrequestreview-6066985847)，[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/45729897774) | 2026-11-26 08:39（北京时间）合并，提交 `416d5f7e8722c2de372bdc59e14df7e43f5b780c`；#7 已关闭，本轮将 Project 自定义工作流状态由 In Review 校正为 Done |
| WP-04 / #8、#9 | [PR #61](https://github.com/Double-Cloth/NetSentinel/pull/61)，[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/61#pullrequestreview-6067099616)，[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/45731845981) | 已合并且两项在 Project 为 Done；#8 正文已记录项目方决定将四方确认及可独立实施默认通过，未据此补造四方签字 |
| 属性与追溯 / #66 | [PR #67](https://github.com/Double-Cloth/NetSentinel/pull/67)、[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/67#pullrequestreview-6103170600)、[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/46268528266) | 2026-11-29 21:53（北京时间）合并至 main，提交 `11a586c`；#66 已关闭，Project 自定义工作流同步为 Done |
| 第 12 周复核 / #68 | [PR #69](https://github.com/Double-Cloth/NetSentinel/pull/69)、[DC2-lgtm 批准](https://github.com/Double-Cloth/NetSentinel/pull/69#pullrequestreview-6103217702)、[CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/46270582232) | 2026-11-29 22:06（北京时间）合并，#68 已关闭，Project 工作流为 Done |

以上 Review 是仓库中的实际成员评审，不代表课堂组间互查。尚无课堂互查记录时保留该事实，本轮 AI 不代填参与者或评语。

## 第12周逐项复核

2026-11-29 对照课程课后交付、实施指导 D03 与 WP-03 复核。原交付数量和需求追溯已满足；本次进一步补齐 SRS 4.2 的手动交互及第5节的 queued 失败路径。下列“具备”表示分析材料齐备，功能实现及产品验收仍由对应工作包完成。

| 标准 | 可核查交付 | 复核结论 |
| --- | --- | --- |
| 至少15个分析类，类名/属性/操作/关联/多重性 | 20类、20张CRC及分析类图 | 具备，覆盖24条需求的核心职责 |
| 细化至少3个用例及活动图 | UC-04、UC-13、UC-19图源与SVG | 具备，含权限、幂等、半行、失败和回滚分支 |
| 至少2张关键状态图，明确事件/守卫/动作 | AnalysisTask、Alert | 具备，补入 queued 校验失败及明确守卫/动作；重启仍保留 queued，终态不可重置 |
| 必要顺序图与用例对应 | 自动采集链与 UC-13 手动复核 | 具备，覆盖 Web/API/Worker/Engine/Repository/Outbox，区分受理、异步执行及提交后通知 |
| 模型源文件入 models/ 并可审阅 | 10组 PlantUML 与 SVG | 具备，修改图源同步渲染 |
| 需求ID ↔ 用例 ↔ 模型元素 | 24行追溯矩阵，FR-13关联自动与手动顺序图 | 具备，NFR保留跨用例约束 |
| 人工Review、CI、PR入库 | PR #60、#67的真实批准和合并记录 | 原交付已完成，本次补充另行评审 |
| 课堂组间互查 | 未找到课堂参与者与评语记录 | 无证据，不能宣称该课堂活动已完成；不影响上述仓库提交物的核查 |

## 可复现校验

在仓库根目录执行以下命令，仅使用 Python 标准库；CI 的“仓库与文档检查”执行相同校验。

```sh
python models/check_models.py
npx --yes markdownlint-cli2@0.24.0
```

校验覆盖 24 条需求的唯一性与同号用例、类定义与 CRC 一致性、每类属性和操作、必需图源清单、追溯引用与 SVG 有效性、关键状态与转换、业务转换的事件/守卫/动作，以及手动顺序图的参与者和异常路径标记。它只验证结构和引用，不判断图源与SVG内容是否同步，也不证明完整业务语义；业务语义仍按评审单人工核对，修改图源须实际渲染。

本轮使用 PlantUML 1.2025.10（与原渲染版本一致）重新生成类图。工具放在仓库外，不加入产品依赖。准备该版本 JAR 后，在根目录执行：

```sh
java "-Djava.awt.headless=true" -jar /path/to/plantuml-1.2025.10.jar -charset UTF-8 -tsvg models/analysis-classes.puml
```

## PR #67 验证与 AI 辅助

2026-11-29 在 Windows amd64、Python 3.13.15、OpenJDK 25.0.4 上完成以下检查，CI 链接另记录在本轮 PR。

| 检查 | 实际结果 |
| --- | --- |
| `python models/check_models.py`（本地加 `-X utf8`） | 20 个分析类及 CRC、24 条需求、9 组图源/SVG 通过 |
| 临时副本故障注入 | 缺少属性、操作、CRC 错配、不存在的类、重复需求、错误用例号、丢失图源引用、缺少关键行为映射、损坏 SVG、未知状态等 10 项均被拒绝；仓库原文件不受影响 |
| PlantUML 1.2025.10 `-failfast2 -tsvg` / `-tpng` | 类图重新渲染成功；检查 PNG 的中文、属性/操作分隔、多重性与边界，无裁切 |
| `npx --yes markdownlint-cli2@0.24.0` | 33 个 Markdown 文件，0 问题 |
| 本轮文档本地链接与 `git diff --check` | 通过 |

Codex 辅助核对课程、Issue、Project 和已合并评审，补充模型、追溯及校验。未进行新的真人访谈、课堂互查或人工批准；本轮修改由其他成员在 PR 中独立审核。没有修改 Go/Web 运行时代码、规则语义、依赖或迁移，业务全链路仍按原工作包验收。

## #68 复核验证与 AI 辅助

2026-11-29 在相同 Windows/Python/Java/PlantUML 环境执行模型结构检查：20类及CRC、24条需求、10组图源/SVG通过。两张状态图和新增手动顺序图均重新生成SVG及临时PNG，检查中文、守卫/动作、分支、注释及边界，无重叠或裁切。

临时副本8项负向检查均被拒绝：整张活动图及SVG丢失、queued失败转换遗漏、告警终态重新开放、状态守卫缺失、状态动作缺失、手动顺序参与者缺失、回滚标记缺失、FR-13手动顺序映射缺失。逐项恢复后正向校验通过，工作区原文件不受故障注入影响。

Markdown检查33文件0问题，本次文档本地链接及 `git diff --check` 通过。完整CI结果记录在补充PR；本次没有运行时变更，本地不重复Go/Web业务测试。Codex完成材料核对、模型修订、结构校验及渲染复核，未代替人工语义批准或执行课堂互查。本次新增分析内容仍须其他成员在补充PR中审核。
