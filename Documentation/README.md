# NetSentinel 文档目录

[项目首页](../README.md) · [部署手册](../deploy/README.md) · [工作台手册](工作台使用指南.md) · [贡献指南](../CONTRIBUTING.md) · [课程交付 D01—D10](Delivery/README.md)

## 按任务查找

| 要做的事 | 操作与核对 |
| --- | --- |
| 使用工作台助手 | [悬浮对话与确认](工作台使用指南.md#工作台助手) · [模型配置](../deploy/README.md#告警调查-agent) · [MCP 契约](Design/API契约_v1.md#工作台助手与-mcp) · [实现决策](ADR/019_工作台助手与MCP.md) |
| 调查告警 | [配置](../deploy/README.md#告警调查-agent) · [使用](工作台使用指南.md#调查告警) · [ADR-018](ADR/018_告警调查Agent.md) · [离线实验](Testing/告警调查Agent回归.md) |
| 首次启动并看见告警 | [初始化管理员](../README.md#首次启动) → [补录合成日志](Testing/ManualBrowserTests/README.md) → [查原文与处置](工作台使用指南.md#从告警到原文) |
| 验证定时采集 | [独立模拟主机](../deploy/lab/README.md) → [登记并预览](../deploy/lab/README.md#登记主机并确认首次采集) → [核对四条规则](../deploy/lab/README.md#在工作台验收) |
| 管理授权来源 | [只读 SFTP 配置](../deploy/README.md#授权采集) · [连接与断点](工作台使用指南.md#接入授权日志源) · [排障](../deploy/README.md#配置与故障定位) |
| 验证规则与通知 | [主机规则](工作台使用指南.md#新建规则与按主机启用) · [手动复核](Implementation/WP-08_手动复核规则版本选择.md) · [飞书与投递恢复](Implementation/WP-15_飞书通知与事务Outbox.md) |
| 更新与恢复 | [升级前检查](../deploy/README.md#升级与回滚) · [离线备份与空卷恢复](Implementation/WP-18_离线数据卷备份恢复.md) · [版本回滚](Implementation/WP-18_版本回滚演练.md) · [发布资产验证](Implementation/WP-18_发布资产与干净环境验证.md) |
| 开发与复验 | [本地启动](../README.md#本地启动) · [模块检查与 CI](../CONTRIBUTING.md#ci-与本地验证) · [独立进程回归](../CONTRIBUTING.md#独立进程回归) · [全栈复核](Testing/WP-17_全栈维护复核.md) |

## 设计与实现

联调时对照 [HTTP API 契约](Design/API契约_v1.md)、[服务端路由](../backend/internal/api/server.go)和[数据库设计](Design/数据库设计_v1.md)。设计规约、工作包和测试报告各自标明适用版本。早期记录中的待办只反映当时进度。

| 范围 | 设计决策 | 实现与用例 |
| --- | --- | --- |
| 系统与存储 | [模块边界](ADR/001_模块化单体与独立引擎.md) · [SQLite](ADR/002_SQLite单连接与事务边界.md) · [依赖](ADR/008_基础工程与依赖选型.md) | [基础工程](Implementation/基础框架交付记录.md) · [设计验证](Implementation/WP-03-04_设计验证记录.md) · [迁移](../backend/migrations/) |
| 身份与权限 | [登录与会话](ADR/006_基础登录与会话.md) | [账号与审计](Implementation/WP-13_账号管理与审计.md) · [注册申请](Implementation/WP-21_访客注册申请.md) |
| 采集与解析 | [采集契约](ADR/009_v0.1_采集与分析契约.md) · [受控轮转](ADR/013_受控日志轮转与跨代次回放.md) · [模拟台](ADR/015_独立模拟台运行环境.md) | [解析](Implementation/WP-06_日志解析交付记录.md) · [持久化](Implementation/WP-06_补录持久化与查询.md) · [补录和查询](Implementation/WP-06_Web补录与证据查询.md) · [解析夹具](../backend/testdata/logs/README.md) |
| 检测与规则 | [排序与窗口](ADR/003_事件排序与闭合窗口.md) · [两阶段序列](ADR/004_结构化规则与两阶段序列.md) · [沙箱预算](ADR/011_规则沙箱隔离与预算.md) | [三类检测与夹具](Implementation/WP-09_三类检测与规则夹具.md) · [规则生命周期](Implementation/WP-10_规则生命周期.md) · [沙箱与证据](Implementation/WP-12_规则沙箱与证据时间线.md) |
| 任务与告警 | [跨批次回放](ADR/010_跨批次来源前缀回放.md) · [指纹与 Outbox](ADR/005_告警指纹与事务Outbox.md) · [处置幂等](ADR/012_告警处置事务与幂等.md) | [固定规则分析](Implementation/WP-08_固定规则分析与告警.md) · [认领与处置](Implementation/WP-14_告警认领与处置.md) |
| Web 工作台 | [界面规范](../DESIGN.md) · [请求管理](ADR/007_前端状态与请求管理.md) · [字体](ADR/014_Web中英文字体.md) · [Ant Design](ADR/016_AntDesign工作台.md) · [浏览器回归决策](ADR/017_隔离浏览器回归.md) | [指标与来源状态](Implementation/WP-16_工作台指标与来源状态.md) · [前端验收](Testing/WP-16_告警与任务前端验收.md) · [全站交互与恢复](Testing/WP-17_全站交互与恢复验收.md) |

## 测试与版本

[隔离浏览器回归](Testing/WP-17_隔离浏览器回归.md)提供临时后端、随机回环端口与真实 Chromium 的复现入口。

- **v0.1**　[交付索引](Implementation/v0.1.0_交付索引.md) · [分析与契约评审](Implementation/v0.1_分析规约与契约评审.md) · [定时采集验收](Implementation/v0.1.0_定时采集与发布验收.md)
- **v0.2**　[重跑与故障验收](Testing/WP-17_v0.2重跑与故障验收.md) · [引擎与幂等抽样](Iterations/v0.2_引擎与幂等抽样复核.md) · [发布准备与回顾](Iterations/v0.2_发布准备与回顾.md)
- **v0.3**　[集成验收](Testing/WP-17_v0.3集成验收.md) · [测量数据](Testing/wp17-v0.3.0.json) · [权限、处置与通知回顾](Iterations/v0.3_权限处置通知抽样与回顾.md)
- **性能**　[十万事件引擎基线](Testing/WP-17_十万事件引擎性能基线.md)与[维护回归及性能对比](Testing/WP-17_维护回归与性能对比.md)分别标注输入、环境和测量范围。实际发布以 [Releases](https://github.com/Double-Cloth/NetSentinel/releases) 为准。

## 规划与需求

[课程资料](CourseMaterials/)收录教师提供的教学进度表、课程要求和各课任务。[项目需求](Requirements/)收录 NetSentinel 的需求规约、追溯矩阵和变更记录。[项目规划](Planning/)包含候选功能，已实现范围请核对上方设计、源码和验收记录。

- **计划**　[章程](Planning/项目章程.md) · [实施指导](Planning/NetSentinel_项目实施指导.md) · [详细计划](Planning/01_详细项目计划书.md) · [功能提案](Planning/02_功能与需求规格.md) · [引擎设计](Planning/03_独立规则引擎详细设计.md) · [前后端设计](Planning/04_前后端与数据实现设计.md) · [测试与追溯计划](Planning/05_测试验收与需求追溯.md)
- **调研**　[调研计划](Planning/需求调研计划.md) · [访谈纪要](Planning/Interviews/) · [调研报告](Planning/需求调研报告.md) · [授权样本与输入规格](Planning/授权样本验证与输入规格记录.md)
- **基线**　[SRS](Requirements/SRS_v1.0.md) · [用例图](Requirements/用例图.md) · [需求分析](Requirements/需求分析规约_v1.md) · [模型与图源](../models/README.md) · [追溯矩阵](Requirements/追溯矩阵_v1.md) · [变更管理](Requirements/变更管理.md) · [评审与发布](Requirements/评审与发布记录.md)

## 课堂评审与交付

- **第 14 周**　[概要设计](Design/概要设计规约_v1.md) · [架构图](../models/architecture-v1.svg) · [评审单](Design/第14周设计评审.md) · [汇报稿 PDF](Design/NetSentinel-第06课概要设计汇报稿.pdf)
- **第 15 周**　[详细设计](Design/详细设计规约_v1.md) · [部署图](../models/deployment-v1.svg) · [迭代计划](Iterations/第15周迭代计划.md) · [测试计划](Testing/第15周测试计划.md) · [评审单](Design/第15周设计评审.md) · [汇报稿 PDF](Design/NetSentinel-第07课详细设计汇报稿.pdf)
- **第 16 周**　[课程检查点与增量复验](Delivery/第16周课程验收.md) · [24 个用例与覆盖率](Testing/第16周测试用例库与回归.md) · [性能样本](Testing/wp17-week16.json) · [发布附件自动部署](../deploy/README.md#发布附件自动部署)
- **答辩**　[交付清单与缺口](Delivery/README.md) · [演示与问答](Delivery/答辩演示脚本.md) · [个人反思](Reflections/README.md) · [贡献互评表](Delivery/贡献核验与真人待办.md) · [AI 使用报告](Delivery/AI使用报告.md) · [两页 PDF](Delivery/NetSentinel-AI使用报告.pdf) · [AI 辅助记录](Delivery/AI辅助工作记录.md)
