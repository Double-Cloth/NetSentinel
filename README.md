# NetSentinel

NetSentinel 面向实验室、小型服务器和教学环境。项目以授权 Nginx、Linux SSH 日志的定时拉取、独立 Go 规则引擎分析和站内告警为主流程，通过 React Web 平台查看来源状态与证据。

## 项目章程摘要

| 项目 | 内容 |
| --- | --- |
| 业务目标 | 将原始日志转化为可解释、可复现、可追溯的安全线索 |
| 核心交付 | Count、Distinct、Sequence 引擎，日志解析，规则版本，分析任务，告警证据与处置 |
| 参与角色 | admin、analyst、auditor，外部集成为飞书自定义机器人 |
| 技术约束 | Go、React + TypeScript、SQLite、单机 Docker Compose |
| 团队 | A 负责需求与解析，B 负责引擎，C 负责服务与运维，D 负责 Web 与质量，可兼任 |
| 过程模型 | 需求基线约束下的增量迭代，按 v0.1、v0.2、v0.3 形成三个可运行交付 |
| 选型理由 | 检测正确性和日志格式存在早期风险，先用最小纵向业务验证，再增加规则能力与产品流程，每轮保留测试、评审与回顾证据 |
| 成功标准 | 三类规则结果正确，重复分析幂等，三角色权限有效，完整业务可复现，课程资料与发布记录对应 |
| 当前阶段 | [v0.3.0 集成验收](Documentation/Testing/WP-17_v0.3集成验收.md) · [版本下载](https://github.com/Double-Cloth/NetSentinel/releases) · [部署与回滚](Documentation/Implementation/WP-18_版本回滚演练.md) · [v0.2.0](https://github.com/Double-Cloth/NetSentinel/releases/tag/v0.2.0) |

## 主流程修订计划

根据第 10 周教师建议及[变更 #58](https://github.com/Double-Cloth/NetSentinel/issues/58)，v0.1.0 的出口是“配置授权日志源 → 定时自动拉取 → 不可变批次 → R-001 自动分析 → 站内告警与证据”。手工上传用于补录与测试，v0.3 增加人工处置、飞书通知、投递恢复与工作台统计。采集网络访问由 backend 承担，引擎读取固定快照。工作包状态及剩余验收见 [v0.1.0 交付索引](Documentation/Implementation/v0.1.0_交付索引.md)。

## 当前实现与目录

```text
engine/                 独立 Go module，仅依赖标准库
  event/                统一事件、类型化字段、输入校验
  predicate/            有界表达式、类型检查与预编译正则
  rule/                 严格 JSON、规范化、快照摘要、不可变编译结果
  detector/             Count、Distinct 闭合窗口与两阶段 Sequence
  finding/              解释、全部证据、逻辑指纹与结果摘要
  runtime/              迭代器、接收器、配额、取消与运行统计
  testdata/rules/        R-001—R-008 确定性候选规则样例
backend/                Go HTTP 服务，进程装配与业务包分离
  cmd/server/           迁移、管理员初始化、服务与健康检查
  internal/             配置、API、SQLite 仓储与身份会话
    parser/             有界 SSH/Nginx 解析、行诊断与稳定事件排序
  migrations/           内嵌编号 SQL 与迁移摘要
  testdata/logs/        确定性 SSH/Nginx 原始日志测试夹具
frontend/src/           React + TypeScript，app/features/shared 分层
deploy/                 多阶段镜像与 Nginx 同源代理
models/                 UML 图源、SVG 与合成 API 契约夹具
Documentation/          课程原文、需求基线、规划、ADR 与实施记录
compose.yml             migrate、api、web 与持久化卷
AGENTS.md               智能体行为与业务不变量
DESIGN.md               中文界面、视觉 token 与交互规范
```

基础代码已实现规则严格解码、带类型谓词、Count、确定性证据与指纹、输入顺序与资源校验、SQLite WAL/外键/事务迁移、HTTP 健康检查、请求标识，以及真实服务状态工作台。根目录规则约束后续实现，模块可通过现有 CI 独立检查。

当前 Web 支持三角色登录、刷新恢复会话、退出登录和真实健康检查；admin 可在系统设置创建用户、调整角色、启停及重置密码，三角色可查询真实审计，详见[账号管理与审计](Documentation/Implementation/WP-13_账号管理与审计.md)。后端已实现 SSH RFC3339/RFC3164、Nginx combined/固定 JSON 模板解析，并用合成原文调用 R-001 验证，边界及结果见[日志解析交付记录](Documentation/Implementation/WP-06_日志解析交付记录.md)。后端补录 API 支持 admin 上传最多 4 MiB 文件，原文、不可变事件、诊断及审计同事务发布，三角色可分页查询和校验原始行，详见[补录持久化与查询](Documentation/Implementation/WP-06_补录持久化与查询.md)。Web 已接入四格式补录、数据集与事件筛选、解析诊断和原文，工作台展示最近输入，见[Web 补录与证据查询](Documentation/Implementation/WP-06_Web补录与证据查询.md)。首次部署默认启用内置 R-001 v1，新的就绪批次自动采用与日志来源匹配的启用规则，admin/analyst 可手动复核或重跑，三角色可查询真实任务、告警及完整原文证据；工作台优先显示待处置告警，见[固定规则分析与告警](Documentation/Implementation/WP-08_固定规则分析与告警.md)。定时采集已接入同一分析链路。部署与恢复见[定时采集与发布验收](Documentation/Implementation/v0.1.0_定时采集与发布验收.md)。三类规则的草稿、不可变发布、启停、历史差异和已有任务的兼容行为见[规则生命周期交付记录](Documentation/Implementation/WP-10_规则生命周期.md)。本次变更实现采集来源的跨批次前缀回放与触发批次所有权，详见[ADR-010](Documentation/ADR/010_跨批次来源前缀回放.md)；规则沙箱、隔离结果与阶段证据时间线见 [WP-12 交付记录](Documentation/Implementation/WP-12_规则沙箱与证据时间线.md)；告警认领、转派、备注、关闭、误报与并发控制见 [WP-14 交付记录](Documentation/Implementation/WP-14_告警认领与处置.md)；受控文件轮转可按 [ADR-013](Documentation/ADR/013_受控日志轮转与跨代次回放.md) 在部署清单中逐源开启，默认关闭。迟到事件会阻止断点推进，当前不支持回填。工作台可查看[来源状态与分析统计](Documentation/Implementation/WP-16_工作台指标与来源状态.md)。在系统设置打开「飞书通知与投递记录」可筛选投递和查询历史。管理员可配置机器人、发测试消息和重投失败记录，见[飞书通知与事务 Outbox](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)。

## 本地启动

需要 Go 1.27.4 及 Node.js 24。Go 模块独立维护，后端通过本地 `replace` 引用引擎。

在第一个终端初始化数据库并启动后端。

```sh
cd backend
go mod download
go run ./cmd/server -migrate
read -rs -p '管理员密码: ' admin_password
printf '%s\n' "$admin_password" | go run ./cmd/server -init-admin admin
unset admin_password
go run ./cmd/server
```

首次初始化在空用户表中创建管理员。用户名为 3—32 位小写字母、数字或下划线，密码至少 12 个字符且最多 72 个 UTF-8 字节。上面的密码输入使用 Bash，PowerShell 可用 `(Read-Host '管理员密码' -MaskInput) | go run ./cmd/server -init-admin admin`。已有管理员时直接启动服务。

后端默认监听 `127.0.0.1:8080`，从 `backend/` 启动时数据保存在 `backend/data/`。可通过 `NETSENTINEL_ADDR` 和 `NETSENTINEL_DATA_DIR` 覆盖。后续启动使用同一数据目录，结构变更通过新增编号迁移完成。

在第二个终端启动 Web。

```sh
cd frontend
npm ci
npm run dev
```

访问 [本地 Web](http://127.0.0.1:5173)，用初始化的账号登录。Vite 将 `/api` 代理到本地后端。工作台的“重新检查”读取 API、数据库迁移与目录可写状态。

| 接口 | 行为 |
| --- | --- |
| `GET /api/v1/health/live` | 进程存活，返回 200 |
| `GET /api/v1/health/ready` | 数据库与迁移、运行目录检查，返回 200 或 503 |
| `POST /api/v1/auth/login` | 校验同源请求与用户名密码，建立会话 |
| `GET /api/v1/auth/me` | 使用会话 Cookie 查询当前用户、权限与 CSRF token |
| `POST /api/v1/auth/logout` | 校验 Origin 和 CSRF 后撤销会话，返回 204 |
| `GET /api/v1/auth/registration-token` | 访客获取短期注册 CSRF 令牌与同源 Cookie |
| `POST /api/v1/auth/register` | 访客选择 auditor 或 analyst 注册；按管理员审核开关决定待审核或立即启用，禁止自助注册 admin |
| `GET/PATCH /api/v1/registration-settings` | 仅 admin 查询或按版本更新注册审核开关，默认开启 |
| `POST /api/v1/datasets` | admin 经 Origin 和 CSRF 校验补录文件，原子发布或复用已有输入 |
| `GET /api/v1/datasets` | 三角色认证分页查询不可变数据集 |
| `GET /api/v1/datasets/{id}/events` | 分页查询有序事件，支持时间、IP、用户名筛选 |
| `GET /api/v1/datasets/{id}/lines` | 分页查看原行位置、分类与诊断 |
| `GET /api/v1/datasets/{id}/lines/{line_no}` | 查询经大小与摘要校验的原始行 |
| `GET /api/v1/rules` | 三角色读取最新发布版本，可按来源、规则类型与启用状态筛选 |
| `POST /api/v1/rules/validate`、`PUT /api/v1/rules/{id}/draft` | admin/analyst 校验三类规则，admin 按修订保存草稿 |
| `POST /api/v1/rules/{id}/publish`、`PATCH /api/v1/rules/{id}/enabled` | admin 按草稿修订与对象版本发布或启停，冲突返回 409 |
| `GET /api/v1/rules/{id}/versions`、`GET /api/v1/rules/{id}/versions/{version}` | 三角色分页读取历史发布版本和指定配置 |
| `POST /api/v1/rules/sandbox`、`GET /api/v1/rules/sandbox/{id}` | admin/analyst 提交候选规则和单个数据集，幂等试跑，结果仅本人或 admin 可查，保留 24 小时 |
| `GET /api/v1/log-sources`、`GET /api/v1/log-sources/{id}/attempts` | 三角色查看来源和采集历史 |
| `POST /api/v1/log-sources`、`PATCH /api/v1/log-sources/{id}`、`POST /api/v1/log-sources/{id}/{test,retry}` | admin 创建和修改来源、提交连接测试或重试 |
| `GET /api/v1/tasks`、`GET /api/v1/tasks/{id}` | 三角色查询真实任务、进度、快照与指标 |
| `POST /api/v1/tasks`、`POST /api/v1/tasks/{id}/rerun` | admin/analyst 经 Origin、CSRF 和幂等键校验创建复核或原快照重跑 |
| `GET /api/v1/alerts`、`GET /api/v1/alerts/{id}` | 三角色筛选、查询真实告警及稳定身份 |
| `GET /api/v1/alerts/{id}/evidence` | 三角色分页查看完整证据，可追溯原始行 |
| `POST /api/v1/alerts/{id}/{claim,assign,actions}` | 按权限认领、转派、备注、关闭或标记误报，校验对象版本和幂等键，同事务保存历史与审计 |
| `GET /api/v1/alerts/{id}/actions`、`GET /api/v1/alerts/assignees` | 三角色分页查看处置历史；admin 读取启用的可转派账号 |

上表摘录常用入口。完整的请求、响应、权限、分页、冲突与通知管理接口见 [HTTP API 契约 v1](Documentation/Design/API契约_v1.md)。响应使用 `data` / `error` 与 `request_id`，原始目录及内部错误只保留在服务端。

首次管理员登录后，可在系统设置创建账号、审核访客申请或关闭注册审核。访客可选择 auditor 或 analyst；默认审核开启，审核关闭时新注册账号立即启用，已有待审核账号仍须逐一启用。补录 `backend/testdata/logs/ssh_r001_hit.log`（格式 `ssh_rfc3339`、来源主机 `server-node-01`）可复现自动任务、一条告警和五条原文证据。升级已有部署前备份完整数据卷并执行新迁移；分析服务仅支持单实例，运行预算与故障恢复见上述实施记录。

## Compose 启动

在根目录运行以下命令，迁移容器成功后启动 API，API 就绪后启动 Web。

```sh
docker compose up --build -d --wait
docker compose ps -a
```

首次部署时，在 Bash 中通过标准输入初始化首个管理员。

```sh
read -rs -p '管理员密码: ' admin_password
printf '%s\n' "$admin_password" | docker compose exec -T api /app/server -init-admin admin
unset admin_password
```

需要定时采集时，按[授权源部署](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)使用只读挂载配置。访问 [容器 Web](http://127.0.0.1:8088)。Web 端口默认绑定本机，可在根目录 `.env` 设置 `NETSENTINEL_WEB_PORT`。使用 HTTPS 反向代理或非本机浏览器 Origin 时，设置 `NETSENTINEL_PUBLIC_ORIGIN` 为浏览器地址的协议、主机和端口，例如 `https://netsentinel.example`。SQLite 使用 `netsentinel-data` 命名卷，停止应用使用 `docker compose down`。升级前停止应用并备份命名卷，迁移后进行就绪检查。离线备份、空卷恢复及隔离演练命令见 [WP-18 离线数据卷备份与恢复](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

## 开发验证

分别在 `engine/` 和 `backend/` 执行以下命令。PowerShell 中保持覆盖率参数的引号。

```sh
gofmt -l .
go vet ./...
go test -race -covermode=atomic '-coverprofile=coverage.out' ./...
go build ./...
```

在 `frontend/` 执行 `npm ci`、`npm run typecheck`、`npm test`、`npm run build`。根目录执行 `npx --yes markdownlint-cli2@0.24.0`。基础测试覆盖 Count 阈值和闭合窗口、分组、重跑确定性、并发运行、配额、取消、接收器失败、规则校验、迁移约束和健康响应，执行记录见[基础框架交付记录](Documentation/Implementation/基础框架交付记录.md)。

## 第 11 周需求交付

[SRS v1.0 发布候选](Documentation/Requirements/SRS_v1.0.md)、[追溯矩阵 v0](Documentation/Requirements/追溯矩阵_v0.md)、[用例图](Documentation/Requirements/用例图.md)、[变更管理](Documentation/Requirements/变更管理.md)及[评审与发布记录](Documentation/Requirements/评审与发布记录.md)对应 Issue #6。按用户 2026-11-25 最新指令，第 11 周任务以其他成员批准 PR、CI 通过并合入 main 为完成条件，不再要求教师签字。来源冲突与技术待办保留供成员评审及后续实现跟踪；`srs-v1.0.0` Release 作为合并后的归档，不作为额外完成门槛。候选需求不代表产品能力已实现。

## 文档导航

第 14 周 [#111](https://github.com/Double-Cloth/NetSentinel/issues/111) 的[概要设计规约](Documentation/Design/概要设计规约_v1.md)从一条跨批次告警讲解系统架构、内外接口和 ADR。配套材料包括[数据库设计与 ER 图](Documentation/Design/数据库设计_v1.md)、[API 契约](Documentation/Design/API契约_v1.md)及[课堂讲解与评审记录](Documentation/Design/第14周设计评审.md)。文档 CI 在内存 SQLite 中执行迁移，核对 ER 实体与键列。

课程 D01—D10 的实际文件、未完成项及演示准备见 [交付证据索引](Documentation/Delivery/README.md)。索引区分已有材料、部分就绪与待真人补充，不代表课程验收或发布批准。

三类检测器共用规则发布、分析任务和沙箱入口。八条候选规则夹具与历史 Count 指纹验证见 [WP-09 交付记录](Documentation/Implementation/WP-09_三类检测与规则夹具.md)。逐条发布、整数证据精度、慢查询轮询及万条事件基准见 [分析链路稳定性验证](Documentation/Implementation/WP-08_固定规则分析与告警.md#2026-12-04-分析链路稳定性验证)。

WP-17 的[独立引擎基线](Documentation/Testing/WP-17_十万事件引擎性能基线.md)与 [v0.3 集成验收](Documentation/Testing/WP-17_v0.3集成验收.md)分别记录算法和完整链路。告警列表显示筛选后的总数，越界可返回首页。示例版本已在隔离环境验证三角色、定时采集、通知超时与恢复。真实外部收件及目标 Linux 主机性能待另验。[抽样与技术回顾](Documentation/Iterations/v0.3_权限处置通知抽样与回顾.md)说明版本范围，课程材料的缺项见 [#28](https://github.com/Double-Cloth/NetSentinel/issues/28)。

第 13 周交付包括[需求分析规约和评审记录](Documentation/Requirements/需求分析规约_v1.md)、[追溯矩阵 v1](Documentation/Requirements/追溯矩阵_v1.md)及[分析模型包](models/README.md)。矩阵覆盖 24 条需求、对应的用例和 21 个分析类，可从类反查需求。文档 CI 执行 `python models/check_models.py`，校验模型结构、关键转换和双向追溯。[第 13 周任务 #98](https://github.com/Double-Cloth/NetSentinel/issues/98)

| 文档 | 阅读内容 |
| --- | --- |
| [项目实施指导](Documentation/NetSentinel_项目实施指导.md) | 原始目标、范围、团队与课程交付约束 |
| [课程要求](Documentation/Requirement/) | 课程原始要求与八次检查点 |
| [详细项目计划书](Documentation/Planning/01_详细项目计划书.md) | 工作分解、依赖、负责人、迭代、风险、课程资料与配置管理 |
| [功能与需求规格](Documentation/Planning/02_功能与需求规格.md) | 22 个功能用例、2 个非功能用例、角色权限、用户故事及业务状态 |
| [独立规则引擎详细设计](Documentation/Planning/03_独立规则引擎详细设计.md) | 事件模型、规则格式、8 条具体规则、算法、窗口边界、证据与版本语义 |
| [前后端与数据实现设计](Documentation/Planning/04_前后端与数据实现设计.md) | 包依赖、解析、任务事务、表结构、API 契约、Web 页面及部署流程 |
| [测试验收与需求追溯](Documentation/Planning/05_测试验收与需求追溯.md) | 规则测试向量、集成与验收、性能方案、分析类、模型计划及课程映射 |

以上规划文档形成于 2026-11-13，由 Codex 辅助起草。阈值、工期、容量和性能预算均属于设计提案，需通过真人调研、团队评审与实测形成基线。框架选型与依赖记录见 [ADR-008](Documentation/ADR/008_基础工程与依赖选型.md)。

## 协作与发布

需求与变更通过 Issue 管理，开发分支经 PR、人工 Review 和 CI 合并至 `main`。需求基线使用 `srs-v1.0.0`，产品增量使用 `v0.1.0`、`v0.2.0`、`v0.3.0`，避免版本命名混淆。每名成员至少主讲一次并完成至少 10 个有效合并 PR，保留两次正式抽样代码评审和两轮以上迭代回顾。

远端仓库为 [Double-Cloth/NetSentinel](https://github.com/Double-Cloth/NetSentinel)，默认分支为 `main`。2026-11-26 核验确认经典分支保护已生效，要求通过 PR、至少一项批准评审、处理完全部讨论并通过 `CI 结果` 检查，禁止强制推送和删除 `main`。协作流程见 [贡献指南](CONTRIBUTING.md)，任务进度见 [Project #4](https://github.com/users/Double-Cloth/projects/4)。

基础 CI 在 push、PR 和手动触发时执行文档检查，并按 `engine/`、`backend/`、`frontend/` 模块接入状态启用 Go/Web 检查。仓库提供缺陷、功能、任务、需求变更 Issue 表单及 PR 模板，协作约定与本地检查命令见 [贡献指南](CONTRIBUTING.md)。
