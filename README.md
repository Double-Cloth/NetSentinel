# NetSentinel

NetSentinel 定时从已授权的 Linux 主机拉取 SSH 或 Nginx 日志，按批次检测异常。值班人员可以从告警查到原始行，认领、备注、转派或关闭告警。重跑同一快照会保留处置记录。

[首次启动](#首次启动) · [验证告警](#浏览器人工测试) · [部署与升级](deploy/README.md) · [工作台手册](Documentation/工作台使用指南.md) · [本地开发](#本地启动) · [课程验收](#项目章程与课程验收) · [文档目录](Documentation/README.md)

| 使用场景 | 从这里开始 |
| --- | --- |
| 在本机体验 | 启动常规工作台，补录[合成日志](Documentation/Testing/ManualBrowserTests/README.md)，无需准备服务器 |
| 演练定时采集 | 按[模拟主机手册](deploy/lab/README.md)接入 `lab-ssh`，验证增量采集、四条 SSH 规则和重跑 |
| 接入授权日志源 | 先配置[只读 SFTP 与目标范围](deploy/README.md#授权采集)，再[登记主机并测试](Documentation/工作台使用指南.md#接入授权日志源) |
| 更新已有实例 | 先按[升级与回滚](deploy/README.md#升级与回滚)核对卷和备份，沿用原启动模式 |

## Compose 启动

准备 Docker Desktop 或 Docker Engine 和支持 `--wait` 的 Docker Compose 插件。在含 [compose.yml](compose.yml) 的仓库根目录运行命令。容器内已包含所需工具，无需在宿主机安装 Go、Node.js 或 SQLite。

### 首次启动

**1. 启动常规工作台。** 默认只监听本机的 8088 端口。如端口已占用，先在根目录的 `.env` 中设置 `NETSENTINEL_WEB_PORT=8089`，之后用对应端口访问。

```sh
docker compose up --build -d --wait
docker compose ps -a
```

首次构建需下载镜像与依赖。看到 `migrate` 显示 `Exited (0)`、`api` 为 `healthy`、`web` 为 `Up` 即可继续。迁移服务完成后会正常退出。启动失败时可用 `docker compose logs --tail=60 migrate api web` 查看原因。

**2. 初始化首个管理员。** 仅空用户表执行一次。用户名为 `admin`，没有默认密码。按提示输入至少 12 个字符、最多 72 个 UTF-8 字节的密码。根据终端任选一组命令。

PowerShell 7.1 及以上版本使用以下命令。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | docker compose exec -T api /app/server -init-admin admin
```

Bash 使用以下命令。

```bash
read -rsp '首次管理员密码 ' admin_password
printf '\n'
printf '%s\n' "$admin_password" | docker compose exec -T api /app/server -init-admin admin
unset admin_password
```

**3. 登录工作台。** 打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)，用 `admin` 和刚设置的密码登录。在「服务状态」确认 API 服务、SQLite 存储和运行目录均为「就绪」。

Windows 可用 `.\start.cmd project` 代替第一步。已接入模拟主机或授权采集时，请先核对[启动模式](deploy/README.md#启动模式)，常规启动会替换采集挂载。

首次启用[飞书通知](deploy/README.md#飞书通知)时，Windows 双击 `notification-key.cmd` 生成配置行。已有部署请保留原密钥。

## 浏览器人工测试

在空白演练环境用管理员登录，保留默认规则，关闭外部通知。演练会写入测试数据和处置记录。

1. 进入「数据集」→「补录授权日志」，选择 `SSH RFC3339`，来源主机填 `lab-gateway`，选中 [01-shift-ssh.log](Documentation/Testing/ManualBrowserTests/01-shift-ssh.log)，点「补录文件」。
2. 确认有效 9 行、异常 0 行、忽略 1 行。自动分析完成后，在「工作台」应看到 1 条 R-001 中危告警和 1 条 R-003 高危告警。
3. 在 R-001 告警点「查看证据」→「查看原始第 9 行」，核对日志里的账号 `ops`。返回详情，认领告警并追加备注。

[完整人工测试手册和三份日志](Documentation/Testing/ManualBrowserTests/README.md)还包括重跑去重、异常行定位、课程站点 404 排查、规则沙箱、手机宽度和断网恢复，每一步都有预期结果。

## 工作台助手

登录后点击右下角的蓝色悬浮球。点「展开对话」放大阅读，点「历史对话」继续之前的问答。对话按账号和角色保存。[本地技能](Documentation/工作台使用指南.md#工作台助手)可核对告警处置历史、任务关联告警和采集记录。[配置 DeepSeek](deploy/README.md#告警调查-agent) 后，可以问「有哪些高危告警需要跟进？」，打开一条记录后接着说「认领这条告警」。管理员还可准备连接测试或重试采集。业务操作需本人确认，审计者只能查询。[内置 MCP 服务](Documentation/Design/API契约_v1.md#工作台助手与-mcp)使用同一套权限和工具。

点「批量认领」可勾选最近 5 条待认领告警，无需模型。要处理筛选结果，在助手返回的告警列表下点「认领这些告警」。[批量处置](Documentation/工作台使用指南.md#助手批量处置)一次最多核对 20 条，确认后逐条显示结果。

## 按需调查告警

在告警详情打开「Agent 调查」，可解释命中或按证据追查关联事件。默认关闭，部署者需[配置可信模型](deploy/README.md#告警调查-agent)。[调查步骤与备注](Documentation/工作台使用指南.md#调查告警)由值班员核对，调查不会改动告警或发送通知。[离线对照实验](Documentation/Testing/告警调查Agent回归.md)不需要真实密钥。

## 停止服务

常规工作台在原目录运行 `docker compose down` 或 `.\stop.cmd project`。这会移除容器，保留命名卷和历史数据。再次启动用第一步的命令，沿用原账号。**不要添加 `-v`。** 其他模式见[停止授权采集](deploy/README.md#授权采集)或[停止演练](deploy/lab/README.md#停止独立演练)。

## 系统架构

```mermaid
flowchart LR
    source["授权日志源"] -->|只读 SFTP| api["Go API 与后台任务"]
    web["React 工作台"] <-->|Nginx 同源代理| api
    api -->|有序事件与规则快照| engine["独立 Go 引擎"]
    engine -->|命中与证据| api
    api <--> volume[("SQLite 与原始文件")]
    api -->|可选通知| bot["飞书"]
```

- [后端](backend/)在迁移成功后启动。原文先落盘，批次、事件、采集断点和适用的分析任务在同一事务中提交。
- [引擎](engine/)按事件时间执行 Count、Distinct 和两阶段 Sequence。跨批次分析只发布触发事件属于当前批次的命中。沙箱试跑不发布正式告警。
- [前端](frontend/)按角色展示告警、来源状态与失败恢复入口。正式告警、证据和投递意图一起发布，[飞书通知](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)在事务外重试，外部收件可能重复。

[构件与事务边界](Documentation/Design/详细设计规约_v1.md) · [部署图](models/deployment-v1.svg) · [HTTP API](Documentation/Design/API契约_v1.md) · [数据库](Documentation/Design/数据库设计_v1.md)

## 本地启动

使用 Go 1.27.5、Node.js 24 和 npm。此模式默认使用 `backend/data/`，与容器数据卷相互独立。两个终端都从项目根目录开始。

**第一次开发启动**时，终端一进入后端目录并执行迁移。

```sh
cd backend
go mod download
go run ./cmd/server -migrate
```

仅空库需初始化管理员。PowerShell 7.1 及以上版本执行以下命令。使用 Bash 时，沿用常规工作台的密码输入步骤，把管道右侧换成 `go run ./cmd/server -init-admin admin`。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | go run ./cmd/server -init-admin admin
```

在同一终端执行 `go run ./cmd/server` 并保持运行。终端二启动前端。

```sh
cd frontend
npm ci
npm run dev
```

打开 [http://127.0.0.1:5173](http://127.0.0.1:5173)。Vite 将 `/api` 代理到 `127.0.0.1:8080`。

**以后开发启动**时，在 `backend/` 执行 `go run ./cmd/server`，在 `frontend/` 执行 `npm run dev`。如新增数据库迁移，先在后端执行 `go run ./cmd/server -migrate`。前端依赖更新后重新执行 `npm ci`。

停止时先在 Vite 终端按 Ctrl+C，再停止 Go 服务。保留 `backend/data/`。

## 项目章程与课程验收

按[项目章程](Documentation/Planning/项目章程.md)，实验室值班员要能解释一次告警从哪里来、谁在处理、重跑后为什么仍能查到处置记录。日志格式和时间窗口最容易影响判断，因此团队采用需求基线约束下的增量迭代。先用五行 SSH 日志打通采集到原文，再验证跨批次关联与重跑，最后加入分权处置、审计和通知。每轮都有独立可运行版本、验收用例和回顾。

[![主线 CI](https://github.com/Double-Cloth/NetSentinel/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Double-Cloth/NetSentinel/actions/workflows/ci.yml?query=branch%3Amain) · [里程碑](https://github.com/Double-Cloth/NetSentinel/milestones?state=all) · [首个可运行版本 v0.1.0](https://github.com/Double-Cloth/NetSentinel/tree/v0.1.0) · [全部 Tag](https://github.com/Double-Cloth/NetSentinel/tags) · [贡献图](https://github.com/Double-Cloth/NetSentinel/graphs/contributors)

| 期末交付物 | 核查入口 |
| --- | --- |
| 调研材料 | [调研计划](Documentation/Planning/需求调研计划.md) · [访谈纪要](Documentation/Planning/Interviews/) · [调研报告](Documentation/Planning/需求调研报告.md) |
| 用户故事 Issue | [账号 #33](https://github.com/Double-Cloth/NetSentinel/issues/33) · [采集 #35](https://github.com/Double-Cloth/NetSentinel/issues/35) · [规则 #39](https://github.com/Double-Cloth/NetSentinel/issues/39) · [分析 #45](https://github.com/Double-Cloth/NetSentinel/issues/45) · [处置 #50](https://github.com/Double-Cloth/NetSentinel/issues/50) · [质量 #55](https://github.com/Double-Cloth/NetSentinel/issues/55) · [24 条故事的模型、提交与测试](Documentation/Requirements/追溯矩阵_v1.md) |
| SRS v1.0 Release | [发布基线 srs-v1.0.0](https://github.com/Double-Cloth/NetSentinel/releases/tag/srs-v1.0.0) · [需求与验收条件](Documentation/Requirements/SRS_v1.0.md#3-需求与用例总表) · [变更申请与评审](Documentation/Requirements/变更管理.md) |
| 分析模型源文件 | [用例图](models/use-cases.puml) · [分析类图](models/analysis-classes.puml) · [全部图源与预览](models/README.md) |
| 设计文档与 ADR | [概要](Documentation/Design/概要设计规约_v1.md) · [详细设计](Documentation/Design/详细设计规约_v1.md) · [架构决策](Documentation/ADR/) · [概要评审单](Documentation/Design/第14周设计评审.md) · [详细评审单](Documentation/Design/第15周设计评审.md) |
| 部署图 | [部署图](models/deployment-v1.svg) · [图源](models/deployment-v1.puml) · [从零部署](#首次启动) |
| 测试计划与 CI 记录 | [测试计划](Documentation/Testing/第15周测试计划.md) · [24 个用例与回归报告](Documentation/Testing/第16周测试用例库与回归.md) · [主线 1f5751e 的 CI](https://github.com/Double-Cloth/NetSentinel/actions/runs/51964543130) · [缺陷 #226](https://github.com/Double-Cloth/NetSentinel/issues/226) → [修复 #236](https://github.com/Double-Cloth/NetSentinel/pull/236) |
| AI 使用报告 | [工具、使用环节与审核案例](Documentation/Delivery/AI使用报告.md) · [两页打印版](Documentation/Delivery/NetSentinel-AI使用报告.pdf) · [过程记录](Documentation/Delivery/AI辅助工作记录.md) |

[第 16 周与全课程核对](Documentation/Delivery/第16周课程验收.md) · [现场演示与问答](Documentation/Delivery/答辩演示脚本.md) · [成员核验与待办](Documentation/Delivery/贡献核验与真人待办.md)

## 文档导航

- [工作台手册](Documentation/工作台使用指南.md)覆盖权限、主机、规则、告警处置和日志清除。[部署手册](deploy/README.md)汇总启动模式、配置、排障和恢复。
- [贡献指南](CONTRIBUTING.md)列出分支流程、模块检查和独立进程回归。[发布版本](https://github.com/Double-Cloth/NetSentinel/releases)与[课程交付证据](Documentation/Delivery/README.md)分别记录。
- [完整文档目录](Documentation/README.md)按任务索引需求、模型、设计决策、实现与验收记录。
