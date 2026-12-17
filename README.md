# NetSentinel

NetSentinel 是面向实验室、小型服务器和教学环境的日志分析平台。它定时拉取已授权的 Linux SSH 和 Nginx 日志，按批次运行规则，将命中结果送到 Web 工作台。值班人员可以从告警追到原始行，认领、备注、转派或关闭告警。重跑相同快照会保留原有处置记录。

[系统架构](#系统架构) · [启动](#compose-启动) · [停止](#停止服务) · [浏览器人工测试](#浏览器人工测试) · [本地开发](#本地启动) · [项目文档](#文档导航)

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

Windows 启动 Docker Desktop 后，在项目根目录运行 [start.cmd](start.cmd) 和 [stop.cmd](stop.cmd)。双击默认操作常规工作台。要同时查看两套工作台的实际访问地址，请在 PowerShell 运行 `.\start.cmd all`。

| 服务 | 启动 | 停止 |
| --- | --- | --- |
| 常规工作台 | `.\start.cmd` | `.\stop.cmd` |
| 独立测试工作台和模拟主机 | `.\start.cmd test` | `.\stop.cmd test` 仅停测试工作台 |
| 独立模拟主机 | `.\start.cmd lab` | `.\stop.cmd lab` |
| 两套工作台和模拟主机 | `.\start.cmd all` | `.\stop.cmd all` |
| 授权采集工作台 | `.\start.cmd sources` | `.\stop.cmd sources` |

每次启动都从当前目录的源码构建，保留数据卷。脚本不会自动拉取远端代码，更新仓库后再次运行即可。构建失败时脚本报错退出，原来运行的服务可能仍在提供旧版本。两个工作台首次使用时分别初始化管理员，请用不同浏览器配置文件登录。若模拟主机仍被其他工作台使用，请保留它运行。

[首次启动](#首次启动) · [更新与重启](#以后每次启动) · [授权采集](#授权采集) · [独立演练](#独立演练) · [本地开发](#本地启动) · [停止服务](#停止服务)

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

**第三步，登录工作台。** 打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)，用 `admin` 和刚设置的密码登录。在「服务状态」确认 API 服务、SQLite 存储和运行目录均为「就绪」。新库还没有日志，可以先用[合成样例](#浏览器人工测试)演练。

### 以后每次启动

在原项目目录使用相同配置。脚本和以下命令都会从本地源码构建，Docker 可复用内容未变的构建层。构建失败时请检查错误，原有服务仍可访问不代表更新成功。

```sh
docker compose up --build -d --wait
```

打开[工作台](http://127.0.0.1:8088)，继续使用原账号。服务已运行时直接访问即可。无需重复初始化管理员。

更新源码前先[停机](#停止服务)并[备份数据卷](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)，再按首次启动命令重新构建。另见[版本回滚](Documentation/Implementation/WP-18_版本回滚演练.md)。

### 授权采集

先按[部署配置](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)设置仓库外的 `NETSENTINEL_SOURCES_HOST_DIR`。此模式沿用常规工作台的数据，每次启动执行下列命令。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml up --build -d --wait
docker compose -f compose.yml -f deploy/compose.sources.yml ps -a
```

空库按[首次启动](#首次启动)初始化，将命令中的 `docker compose` 换成 `docker compose -f compose.yml -f deploy/compose.sources.yml`。登录后[登记来源并测试连接](#接入授权日志源)。

### 独立演练

使用未设置 `COMPOSE_*` 和 `NETSENTINEL_*` 环境变量的终端，避免覆盖[测试配置](deploy/lab/test.env)。确认 `172.30.139.0/24` 和本机 18088 端口可用。常规工作台与测试工作台可同时运行，请用不同浏览器配置文件或隐私窗口分别登录，同一主机的不同端口会共享 Cookie。

**第一步，启动独立模拟主机。** 只需要模拟日志时执行这一组即可。为加载挂载脚本的改动，每次启动都会重建模拟主机容器并保留卷。共享该主机的采集可能短暂中断，自动写入会重新开始一轮演练。模拟主机使用内部网络，不发布 SSH 端口。

```sh
docker compose -p netsentinel-lab -f deploy/lab/compose.yml up --build --force-recreate -d --wait
docker compose -p netsentinel-lab -f deploy/lab/compose.yml ps -a
```

确认 `prepare` 以 0 退出，`host` 和 `stream` 运行中。若只暂停过写入，执行 `docker compose -p netsentinel-lab -f deploy/lab/compose.yml start stream` 即可。

**第二步，启动测试工作台。** 该项目单独保存账号、批次和告警，只读挂载模拟主机的授权配置。不要混用真实来源配置。过去使用默认项目演练的数据仍在原卷中，不会自动迁移。

```sh
docker compose -p netsentinel-test --env-file deploy/lab/test.env up --build -d --wait
docker compose -p netsentinel-test --env-file deploy/lab/test.env ps -a
```

确认 `migrate` 以 0 退出、`api` 健康且 `web` 在运行。排障时将对应命令的 `ps -a` 换为 `logs --tail=60`。

**第三步，仅在测试库用户表为空时创建管理员。** 账号为 `admin`，密码要求同[首次启动](#首次启动)。

PowerShell 7.1 及以上版本使用以下命令。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | docker compose -p netsentinel-test --env-file deploy/lab/test.env exec -T api /app/server -init-admin admin
```

Bash 使用以下命令。

```bash
read -rsp '首次管理员密码 ' admin_password
printf '\n'
printf '%s\n' "$admin_password" | docker compose -p netsentinel-test --env-file deploy/lab/test.env exec -T api /app/server -init-admin admin
unset admin_password
```

登录[测试工作台](http://127.0.0.1:18088)，按[模拟主机手册](deploy/lab/#登记主机并确认首次采集)绑定 `lab-ssh`，或使用[人工测试日志](Documentation/Testing/manual/README.md)补录。演练后按[停止步骤](#停止独立演练)关闭服务。

## 本地启动

修改代码时可用 Go 1.27.5、Node.js 24 和 npm 直接启动。此模式默认使用 `backend/data/`，与容器数据卷相互独立。两个终端都从项目根目录开始。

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

## 停止服务

在仓库根目录执行 `docker compose ls` 核对项目，选择与[启动方式](#compose-启动)一致的一组命令。以下操作保留命名卷、账号、原文和历史。不要添加 `-v`。如需离线备份，请先[停止写入并核对卷名](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

### 停止常规工作台

```sh
docker compose down
```

### 停止授权采集

保留启动时使用的 `NETSENTINEL_SOURCES_HOST_DIR` 设置。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml down
```

### 停止独立演练

**只暂停自动写入**时执行下列命令。模拟主机仍支持只读采集和手动演练。

```sh
docker compose -p netsentinel-lab -f deploy/lab/compose.yml stop stream
```

**结束演练**时先停止测试工作台，再停止模拟主机。只运行了模拟主机时只执行第二行。若有其他工作台仍在采集此主机，先停用对应来源或保留主机运行。

```sh
docker compose -p netsentinel-test --env-file deploy/lab/test.env down
docker compose -p netsentinel-lab -f deploy/lab/compose.yml stop
```

`stop` 保留主机容器、网络、密钥和日志。用下列命令核对，测试工作台应无容器，模拟主机应无运行中的服务。

```sh
docker compose -p netsentinel-test --env-file deploy/lab/test.env ps -a
docker compose -p netsentinel-lab -f deploy/lab/compose.yml ps
```

按[独立演练](#独立演练)恢复。旧版使用默认项目接入模拟主机的工作台仍需沿用原命令 `docker compose -f compose.yml -f deploy/compose.lab.yml down`，执行前务必确认该项目就是要停的工作台。

### 停止本地开发

先在运行 Vite 的终端按 Ctrl+C，再在运行 Go 服务的终端按 Ctrl+C。保留 `backend/data/`，下次按[本地启动](#本地启动)继续使用。

## 浏览器人工测试

请在隔离测试环境用管理员登录。演练会写入测试数据和处置记录，无需准备真实服务器、外部机器人或额外测试工具。

1. 进入「数据集」→「补录授权日志」，选择 `SSH RFC3339`，来源主机填 `lab-gateway`，选中 [01-shift-ssh.log](Documentation/Testing/manual/01-shift-ssh.log)，点「补录文件」。
2. 确认有效 9 行、异常 0 行、忽略 1 行。自动分析完成后，在「工作台」应看到 1 条 R-001 中危告警和 1 条 R-003 高危告警。
3. 在 R-001 告警点「查看证据」→「查看原始第 9 行」，核对日志里的账号 `ops`。返回详情，认领告警并追加备注。

[完整人工测试手册和三份日志](Documentation/Testing/manual/README.md)还包括重跑去重、异常行定位、课程站点 404 排查、规则沙箱、手机宽度和断网恢复，每一步都有预期结果。

## 独立模拟主机

要持续演练采集、自动分析和工作台告警，请按[模拟主机操作说明](deploy/lab/README.md)启动独立的只读 SFTP 来源。主机每隔 8 至 20 秒模拟一次日常登录，启动时和之后每 15 分钟演练四条 SSH 规则，也可在终端立即触发。

## 接入授权日志源

默认部署可以直接补录文件。要定时拉取，请按[只读 SFTP 部署说明](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)准备授权清单和密钥，将 `NETSENTINEL_SOURCES_HOST_DIR` 指向仓库外的受控目录。按[授权采集](#授权采集)启动。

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

若提示迁移摘要变化，请核对源码版本和卷名，保留原卷，切勿手工修改迁移记录。服务兼容第 0012 号迁移已核实的 Windows 换行版本。

按[对应环境的说明](#停止服务)停止服务，保留数据卷供恢复。停机备份需同时保留数据库、原文及卷外部署配置，优先在独立空卷[验证恢复](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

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
