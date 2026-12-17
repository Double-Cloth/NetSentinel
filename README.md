# NetSentinel

NetSentinel 是面向实验室、小型服务器和教学环境的日志分析平台。它定时拉取已授权的 Linux SSH 和 Nginx 日志，按批次运行规则，将命中结果送到 Web 工作台。值班人员可以从告警追到原始行，认领、备注、转派或关闭告警。重跑相同快照会保留原有处置记录。

[系统架构](#系统架构) · [首次启动](#首次启动) · [以后每次启动](#以后每次启动) · [浏览器人工测试](#浏览器人工测试) · [本地开发](#本地启动) · [项目文档](#文档导航)

## 系统架构

单机部署运行 Web 和 API 两个长期服务。迁移容器先执行 SQL，成功后 API 才启动。采集、分析、规则沙箱和通知由同一 Go 进程调度，检测引擎只处理有序事件。

```mermaid
flowchart TB
    browser["浏览器 · React 工作台"]
    source["已授权日志源"]
    bot["飞书机器人（可选）"]
    subgraph host["单机 Docker Compose"]
        web["Nginx · 静态资源与同源代理"]
        subgraph api["Go API 进程"]
            http["HTTP API · 会话 / 权限 / 审计"]
            pull["定时采集 · 断点与轮转"]
            batch["解析、排序与批次发布"]
            run["分析 Worker · 规则快照"]
            engine["独立 Go 引擎<br/>Count / Distinct / Sequence"]
            publish["暂存与事务发布"]
            notify["通知 Worker · 有限重试"]
        end
        subgraph volume["持久化卷"]
            db[("SQLite · 任务 / 告警 / 证据 / Outbox")]
            files[("原始日志文件")]
        end
    end
    browser <-->|"同源 HTTP"| web
    web <-->|"/api/v1"| http
    source -->|"只读 SFTP 拉取"| pull
    pull --> batch
    http -->|"管理员补录"| batch
    batch -->|"同步原文"| files
    batch -->|"批次、断点与排队"| db
    db -->|"领取任务"| run
    run -->|"有序事件"| engine
    engine -->|"Finding"| publish
    publish -->|"告警、证据与投递意图"| db
    http <-->|"查询与处置"| db
    files -->|"校验后读取"| http
    db -->|"领取投递"| notify
    notify -->|"记录结果"| db
    notify -->|"HTTPS"| bot
    classDef core fill:#e1f5f0,stroke:#006962,color:#121c26
    class engine,publish,db core
```

- **数据边界**　原文先落盘。批次、事件、采集断点与适用的分析任务在同一事务中提交。分析时按固定前缀回放，只发布触发事件属于本批次的命中。
- **失败恢复**　引擎运行失败时不发布暂存结果。重跑复用相同指纹的告警和人工处置。飞书发送在事务外进行，失败可在「系统设置」查看投递记录。外部收件可能重复。
- **查询与证据**　工作台和列表通过 [API 摘要视图](Documentation/Design/API契约_v1.md#告警证据与处置)读取分组和触发时间。详情保留完整解释，原始行按各自所属批次定位。

## Compose 启动

推荐使用 Docker Desktop 或 Docker Engine 和支持 `--wait` 的 Docker Compose 插件。启动 Docker，下载并解压[项目源码](https://github.com/Double-Cloth/NetSentinel)或克隆仓库。以下操作都在含 `compose.yml` 的项目根目录执行。使用容器时无需另装 Go、Node.js 或 SQLite。

### 首次启动

**第一步，构建并启动服务。** 默认只监听本机的 8088 端口。如端口已占用，先在根目录的 `.env` 中设置 `NETSENTINEL_WEB_PORT=8089`，之后用对应端口访问。

```sh
docker compose up --build -d --wait
docker compose ps -a
```

首次构建需下载镜像与依赖。看到 `migrate` 显示 `Exited (0)`、`api` 为 `healthy`、`web` 为 `Up` 即可继续。迁移服务完成后会正常退出。启动失败时可用 `docker compose logs --tail=60 migrate api web` 查看原因。

**第二步，初始化第一个管理员。** 仅空用户表执行一次。用户名为 `admin`，没有默认密码。按提示输入至少 12 个字符、最多 72 个 UTF-8 字节的密码。根据终端任选一组命令。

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

**第三步，登录工作台。** 打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)，用 `admin` 和刚设置的密码登录。在「服务状态」确认 API 服务、SQLite 存储和运行目录均为「就绪」。新库还没有日志，可以先用下方的合成样例演练。

### 以后每次启动

在原项目目录使用相同配置，启动 Docker 后执行一条命令。

```sh
docker compose up -d --wait
```

打开[工作台](http://127.0.0.1:8088)，继续使用原账号。服务已运行时直接访问即可。无需重复初始化管理员。

- **停止服务**时执行 `docker compose down`。账号、数据集、原文和处置历史保存在 `netsentinel-data` 命名卷中。请勿加 `-v`，它会删除卷。
- **更新源码**时先停机并[备份数据卷](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)，再执行 `docker compose up --build -d --wait`。启动后核对服务状态。另见[版本回滚](Documentation/Implementation/WP-18_版本回滚演练.md)。
- **已配置定时采集**时，启动、初始化和停止都要沿用原来的配置目录与 Compose 文件组合，见[接入授权日志源](#接入授权日志源)。

## 浏览器人工测试

请在隔离测试环境用管理员登录。演练会写入测试数据和处置记录，无需准备真实服务器、外部机器人或额外测试工具。

1. 进入「数据集」→「补录授权日志」，选择 `SSH RFC3339`，来源主机填 `lab-gateway`，选中 [01-shift-ssh.log](Documentation/Testing/manual/01-shift-ssh.log)，点「补录文件」。
2. 确认有效 9 行、异常 0 行、忽略 1 行。自动分析完成后，在「工作台」应看到 1 条 R-001 中危告警和 1 条 R-003 高危告警。
3. 在 R-001 告警点「查看证据」→「查看原始第 9 行」，核对日志里的账号 `ops`。返回详情，认领告警并追加备注。

[完整人工测试手册和三份日志](Documentation/Testing/manual/README.md)还包括重跑去重、异常行定位、课程站点 404 排查、规则沙箱、手机宽度和断网恢复，每一步都有预期结果。

## 独立模拟主机

要持续演练采集、自动分析和工作台告警，请按[模拟主机操作说明](deploy/lab/README.md)启动独立的只读 SFTP 来源。主机每隔 8 至 20 秒模拟一次日常登录，启动时和之后每 15 分钟演练四条 SSH 规则，也可在终端立即触发。

## 接入授权日志源

默认部署可以直接补录文件。要定时拉取，请按[只读 SFTP 部署说明](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)准备授权清单和密钥，将 `NETSENTINEL_SOURCES_HOST_DIR` 指向仓库外的受控目录。将上述命令中的 `docker compose` 换为 `docker compose -f compose.yml -f deploy/compose.sources.yml`。

管理员在「系统设置」→「日志源与采集设置」点击「添加主机」，填写来源主机名、日志格式和采集间隔。没有可用授权条目时可先保存，主机显示为「待授权」。部署者更新外部 `sources.json` 并重启 API 后，在主机详情刷新授权条目，选择并保存绑定。已有授权条目也可在添加时直接绑定。绑定后不能更换目标，建议先测试连接，再启用定时采集。新批次按来源匹配已启用的规则。默认启用 SSH 规则 R-001、R-003、R-004、R-005 v1。升级时仅在同来源有可用名额且没有同名草稿或发布版本时补装后三条规则，保留原有启停状态及历史快照。[其他规则样例](engine/testdata/rules/)可先在沙箱试跑，需发布并启用才会参与自动分析。

[飞书通知和投递恢复](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)为可选配置。使用 HTTPS 反向代理时，将 `NETSENTINEL_PUBLIC_ORIGIN` 设为浏览器实际使用的协议、主机和端口。勿提交密钥、会话、Webhook 地址、运行数据库或未脱敏日志。

## 配置与故障定位

| 配置项 | 生效位置与默认行为 |
| --- | --- |
| `NETSENTINEL_WEB_PORT` | Compose 的本机端口，默认 `8088` |
| `NETSENTINEL_ADDR`、`NETSENTINEL_DATA_DIR` | Go 进程默认 `127.0.0.1:8080`、`./data`。Compose 容器内固定为 `0.0.0.0:8080`、`/data` |
| `NETSENTINEL_PUBLIC_ORIGIN` | 精确到协议、主机和非默认端口，不带路径。未配置时仅接受回环主机的写入来源 |
| `NETSENTINEL_SOURCES_HOST_DIR`、`NETSENTINEL_SOURCES_DIR` | 前者由[采集覆盖配置](deploy/compose.sources.yml)只读挂载，后者由 Go 进程读取。不启用时可继续补录 |
| `NETSENTINEL_NOTIFICATION_KEY` | 飞书配置加密密钥，按[密钥说明](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)注入，独立于卷备份保存 |

根目录 `.env` 供 Compose 读取。直接启动 Go 时通过进程环境传入配置。出现故障时先看 `docker compose ps -a` 和 `docker compose logs --tail=60 migrate api web`。登录后可在工作台区分存储、目录、日志源和投递状态。API 错误携带的请求标识对应服务端 `request_id`。排障时只分享脱敏信息。

卸载本机服务可执行 `docker compose down`，保留数据卷供恢复。停机备份需同时保留数据库、原文及卷外部署配置，优先在独立空卷[验证恢复](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

## 本地启动

修改代码时可用 Go 1.27.5、Node.js 24 和 npm 直接启动。此模式默认使用 `backend/data/`，与容器数据卷相互独立。两个终端都从项目根目录开始。

**第一次开发启动**时，终端一进入后端目录并执行迁移。

```sh
cd backend
go mod download
go run ./cmd/server -migrate
```

仅空库需初始化管理员。PowerShell 7.1 及以上版本执行以下命令。使用 Bash 时，沿用上面的密码输入步骤，把管道右侧换成 `go run ./cmd/server -init-admin admin`。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | go run ./cmd/server -init-admin admin
```

在同一终端执行 `go run ./cmd/server` 并保持运行。终端二启动前端。

```sh
cd frontend
npm ci
npm run dev
```

打开 [http://127.0.0.1:5173](http://127.0.0.1:5173)。Vite 将 `/api` 代理到 `127.0.0.1:8080`。停止时在两个终端分别按 Ctrl+C。

**以后开发启动**时，在 `backend/` 执行 `go run ./cmd/server`，在 `frontend/` 执行 `npm run dev`。如新增数据库迁移，先在后端执行 `go run ./cmd/server -migrate`。前端依赖更新后重新执行 `npm ci`。

## 文档导航

[完整文档目录](Documentation/README.md) · [个人反思](Documentation/Reflections/README.md) · [团队迭代回顾](Documentation/Iterations/)

| 主题 | 入口 |
| --- | --- |
| 项目目标、团队与里程碑 | [项目章程](Documentation/Planning/项目章程.md) · [详细计划](Documentation/Planning/01_详细项目计划书.md) · [交付证据](Documentation/Delivery/README.md) |
| 需求与分析 | [SRS](Documentation/Requirements/SRS_v1.0.md) · [需求分析](Documentation/Requirements/需求分析规约_v1.md) · [追溯矩阵](Documentation/Requirements/追溯矩阵_v1.md) · [模型](models/README.md) |
| 系统设计 | [概要设计](Documentation/Design/概要设计规约_v1.md) · [数据库](Documentation/Design/数据库设计_v1.md) · [API 契约](Documentation/Design/API契约_v1.md) · [Web 设计](DESIGN.md) · [技术决策](Documentation/ADR/) |
| 功能实现 | [独立 Go 引擎](engine/) · [Go 服务与 SQLite](backend/) · [React 与 TypeScript](frontend/) · [部署](deploy/) |
| 测试与版本 | [人工演练](Documentation/Testing/manual/README.md) · [集成验收](Documentation/Testing/WP-17_v0.3集成验收.md) · [维护回归与性能对比](Documentation/Testing/WP-17_维护回归与性能对比.md) · [版本下载](https://github.com/Double-Cloth/NetSentinel/releases) |

## 开发验证

模块检查、依赖安装和 CI 要求见[贡献指南](CONTRIBUTING.md#ci-与本地验证)。人工演练使用真实 Web 操作，工程检查另行记录。

## 协作与发布

先建 [Issue](https://github.com/Double-Cloth/NetSentinel/issues)，纳入 [Project #4](https://github.com/users/Double-Cloth/projects/4)，再从功能分支提交 PR。通过 CI、解决讨论并取得其他成员的人工批准后合入 `main`。产品增量使用 `v0.1.0`、`v0.2.0`、`v0.3.0`，需求基线使用 `srs-v1.0.0`。候选需求与待评审材料见[规划目录](Documentation/Planning/)。
