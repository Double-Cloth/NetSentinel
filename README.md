# NetSentinel

NetSentinel 是面向实验室、小型服务器和教学环境的日志分析平台。它定时拉取已授权的 Linux SSH 和 Nginx 日志，按批次运行规则，将命中结果送到 Web 工作台。值班人员可以从告警追到原始行，认领、备注、转派或关闭告警。重跑相同快照会保留原有处置记录。

[系统架构](#系统架构) · [启动](#compose-启动) · [停止](#停止服务) · [浏览器人工测试](#浏览器人工测试) · [本地开发](#本地启动) · [项目文档](#文档导航)

## 系统架构

单机部署运行 Web 和 API 两个长期服务。迁移容器先执行 SQL，成功后 API 才启动。采集、分析、规则沙箱和通知由同一 Go 进程调度，检测引擎只处理有序事件。

```mermaid
flowchart TB
    browser["浏览器 · React 工作台"]
    source["已授权日志源<br/>Linux SSH / Nginx"]
    bot["飞书机器人（可选）"]
    subgraph host["单机 Docker Compose"]
        web["Nginx · 静态资源与同源代理"]
        migrate["一次性迁移 · 历史摘要校验"]
        subgraph api["Go API 进程"]
            http["HTTP API · 会话 / 权限 / 审计"]
            pull["定时采集 · 断点与轮转"]
            batch["解析、排序与批次发布"]
            run["分析 Worker · 正式任务与固定快照"]
            sandbox["沙箱 · 单批次试跑"]
            engine["独立 Go 引擎<br/>Count / Distinct / Sequence"]
            publish["暂存与事务发布"]
            notify["通知 Worker · 有限重试"]
        end
        subgraph volume["持久化卷"]
            db[("SQLite · 任务 / 告警 / 证据 / Outbox")]
            files[("原始日志文件")]
        end
    end
    migrate -->|"启动前升级"| db
    browser <-->|"同源 HTTP"| web
    web <-->|"/api/v1"| http
    source -->|"只读 SFTP 拉取"| pull
    pull --> batch
    http -->|"管理员补录"| batch
    batch -->|"同步原文"| files
    batch -->|"批次、断点与排队"| db
    db -->|"领取任务"| run
    http -->|"提交试跑"| sandbox
    db -->|"单批次事件"| sandbox
    sandbox -->|"候选规则"| engine
    engine -->|"试跑结果"| sandbox
    sandbox -->|"仅写沙箱记录"| db
    run -->|"有序事件"| engine
    engine -->|"正式 Finding"| publish
    publish -->|"告警、证据与投递意图"| db
    http <-->|"查询与处置"| db
    files -->|"校验后读取"| http
    db -->|"领取投递"| notify
    notify -->|"记录结果"| db
    notify -->|"HTTPS"| bot
    classDef core fill:#e1f5f0,stroke:#006962,color:#121c26
    classDef external fill:#eaf3ff,stroke:#1677ff,color:#121c26
    class browser,source,bot external
    class engine,publish,db core
```

- **数据边界**　原文先落盘。批次、事件、采集断点与适用的分析任务在同一事务中提交。分析时按固定前缀回放，只发布触发事件属于本批次的命中。
- **失败恢复**　引擎运行失败时不发布暂存结果。重跑复用相同指纹的告警和人工处置。飞书发送在事务外进行，失败可在「系统设置」查看投递记录。外部收件可能重复。
- **查询与证据**　工作台和列表通过 [API 摘要视图](Documentation/Design/API契约_v1.md#告警证据与处置)读取分组和触发时间。详情保留完整解释，原始行按各自所属批次定位。

## Compose 启动

Windows 启动 Docker Desktop 后，在项目根目录运行 [start.cmd](start.cmd) 和 [stop.cmd](stop.cmd)。首次接入独立测试主机 `lab-ssh` 时，请在 PowerShell 运行 `.\start.cmd all`。之后双击启动会恢复该工作台的演练接入，并等待只读主机就绪。

| 服务 | 启动 | 停止 |
| --- | --- | --- |
| 启动时恢复已有演练接入，停止时只停工作台 | `.\start.cmd` | `.\stop.cmd` |
| 显式切回常规工作台 | `.\start.cmd project` | `.\stop.cmd project` |
| 仅启动或停止日志生成主机 `lab-ssh` | `.\start.cmd test` | `.\stop.cmd test` |
| 工作台接入 `lab-ssh` | `.\start.cmd all` | `.\stop.cmd all` |
| 授权采集工作台 | `.\start.cmd sources` | `.\stop.cmd sources` |

脚本使用本机源码并保留数据卷。更新前请先阅读[升级与回滚步骤](#以后每次启动)。工作台默认访问 [127.0.0.1:8088](http://127.0.0.1:8088)。`test` 和 `lab` 等效，只操作独立日志主机，显示[本机模拟台](http://127.0.0.1:8090)、模拟台密码和 Docker 内网 SFTP 地址。分别启动常规工作台和测试主机不会接通采集，请使用 `.\start.cmd all`。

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

升级到含 [0017](backend/migrations/0017_source_connection.sql) 的版本时，旧主机继续使用原授权条目和断点。表单配置保存在 SQLite，备份需同时保管卷外密钥目录和授权范围。

升级到含 [0016](backend/migrations/0016_active_alerts.sql) 的版本时，迁移会为待处置告警建立索引。大库需预留建索引的时间与磁盘空间。旧版 API 会拒绝已升级的库，回滚时用对应版本的迁移前备份。

更新源码前先[停机](#停止服务)并[备份数据卷](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)，再按首次启动命令重新构建。另见[版本回滚](Documentation/Implementation/WP-18_版本回滚演练.md)。

### 授权采集

先按[部署配置](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)设置仓库外的 `NETSENTINEL_SOURCES_HOST_DIR`。此模式沿用常规工作台的数据，每次启动执行下列命令。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml up --build -d --wait
docker compose -f compose.yml -f deploy/compose.sources.yml ps -a
```

空库按[首次启动](#首次启动)初始化，将命令中的 `docker compose` 换成 `docker compose -f compose.yml -f deploy/compose.sources.yml`。登录后[登记来源并测试连接](#接入授权日志源)。

### 独立演练

**仅启动模拟主机**时运行 `.\start.cmd test` 或以下命令。确认 Docker 内网段 `172.30.139.0/24` 可用。`lab-ssh` 在 `172.30.139.10:2222` 提供只读 SFTP，不对宿主机开放 SSH 端口。模拟台进程每次启动都会更换[模拟台密码](deploy/lab/README.md#模拟台)并关闭自动写入，保留采集密钥和日志。重复运行 `start.cmd test`、`start.cmd lab` 或 `start.cmd all` 也会重建模拟台。直接运行 Compose 的 `up` 若复用正在运行的进程，密码和计划保持不变。

```sh
docker compose -p netsentinel-lab -f deploy/lab/compose.yml up --build -d --wait
docker compose -p netsentinel-lab -f deploy/lab/compose.yml ps -a
```

确认 `prepare` 以 0 退出，`host` 和 `stream` 运行中。打开[模拟台](http://127.0.0.1:8090)，按[场景操作说明](deploy/lab/README.md#模拟台)单次生成、启动持续生成或停止自动写入。若用 Compose 停止过整个模拟台，执行 `docker compose -p netsentinel-lab -f deploy/lab/compose.yml start stream` 即可。

**让项目采集模拟日志**时运行 `.\start.cmd all`，它会先启动模拟主机，再用以下配置启动原工作台。已单独启动主机时，也可直接执行下列命令。

```sh
docker compose -f compose.yml -f deploy/compose.lab.yml up --build -d --wait
```

此模式沿用项目账号和数据卷，API 只读挂载模拟主机授权配置。切换到该模式会替换真实来源挂载，演练记录和告警会保存在项目中。请在适合演练的环境使用，提前检查外部通知。空库按[首次启动](#首次启动)创建管理员，登录工作台后按[模拟主机手册](deploy/lab/README.md#登记主机并确认首次采集)绑定 `lab-ssh` 并启用采集。

演练期间，`.\stop.cmd` 会停止工作台并保留容器，`.\start.cmd` 会沿用 API 的演练授权卷。默认启动会确保只读 SFTP 主机已启动，不开启自动写入。启动脚本在本机 `.lab-access-<Compose 项目名>` 记住成功的演练接入，不记录凭据。即使工作台容器已移除，下次运行 `.\start.cmd` 也会自动重新挂载。若同时需要模拟台，请用 `.\start.cmd all`。直接执行常规 `docker compose up` 不读取脚本标记，可能移除挂载。旧环境已丢失接入时先运行一次 `.\start.cmd all`。若要退出演练，先停用 `lab-ssh` 定时采集，再运行 `.\start.cmd project`。真实授权采集仍需每次使用 `.\start.cmd sources`。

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

**只暂停自动写入**时，在模拟台点「停止自动写入」。如需同时关闭模拟台，执行下列命令。模拟主机仍支持只读采集和手动演练。

```sh
docker compose -p netsentinel-lab -f deploy/lab/compose.yml stop stream
```

**只停止日志主机**时，先停用对应定时采集，再运行 `.\stop.cmd test` 或以下命令。工作台继续运行，主机密钥和日志保留。

```sh
docker compose -p netsentinel-lab -f deploy/lab/compose.yml stop
```

**同时停止工作台和日志主机**时，运行 `.\stop.cmd all` 或按顺序执行以下命令。

```sh
docker compose -f compose.yml -f deploy/compose.lab.yml down
docker compose -p netsentinel-lab -f deploy/lab/compose.yml stop
```

### 停止本地开发

先在运行 Vite 的终端按 Ctrl+C，再在运行 Go 服务的终端按 Ctrl+C。保留 `backend/data/`，下次按[本地启动](#本地启动)继续使用。

## 浏览器人工测试

请在隔离测试环境用管理员登录。演练会写入测试数据和处置记录，无需准备真实服务器、外部机器人或额外测试工具。

1. 进入「数据集」→「补录授权日志」，选择 `SSH RFC3339`，来源主机填 `lab-gateway`，选中 [01-shift-ssh.log](Documentation/Testing/manual/01-shift-ssh.log)，点「补录文件」。
2. 确认有效 9 行、异常 0 行、忽略 1 行。自动分析完成后，在「工作台」应看到 1 条 R-001 中危告警和 1 条 R-003 高危告警。
3. 在 R-001 告警点「查看证据」→「查看原始第 9 行」，核对日志里的账号 `ops`。返回详情，认领告警并追加备注。

[完整人工测试手册和三份日志](Documentation/Testing/manual/README.md)还包括重跑去重、异常行定位、课程站点 404 排查、规则沙箱、手机宽度和断网恢复，每一步都有预期结果。

## 独立模拟主机

按[模拟主机操作说明](deploy/lab/README.md)启动独立的只读 SFTP 来源。登录模拟台后选择场景，点「单次生成」写入一轮，或点「持续生成」启动定时写入。首次采集会从头读取已有日志，旧版积累的演练记录也可能触发告警。

## 接入授权日志源

默认部署可以直接补录文件。要定时拉取，请按[只读 SFTP 部署说明](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)准备专用只读密钥目录，将 `NETSENTINEL_SOURCES_HOST_DIR` 指向该目录。用 `NETSENTINEL_SOURCE_TARGETS` 一次性限定表单可连接的 IP 或网段和端口，例如 `192.0.2.0/24:22`。按[授权采集](#授权采集)启动，无需创建 `sources.json`。

1. 管理员进入「源主机」→「添加主机」，在弹窗中选择连接方式。填写主机名、解析格式和间隔。已有主机点「查看与编辑」。
2. 选择「手动配置 SFTP」，填写 IP、端口、只读账号、日志和代次文件路径，选择已核验的主机公钥及客户端私钥文件名。只有导出端支持交接声明时才开启受控轮转。也可选择「编辑 sources.json」直接录入清单。已在服务器预先加载的连接可用「绑定授权条目」选择。
3. 保存后点「测试连接与预览」，核对结果再启用定时采集。修改表单无需重启。尚未准备好连接时选「稍后配置」。原有清单仍可用，编辑其中的连接参数并保存后，该主机改用数据库配置。

**直接编辑清单**　在「编辑 sources.json」里修改模板、粘贴[清单示例](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#兼容既有清单)或点「打开文件」读取本地 UTF-8 文件。展开「字段说明与可用密钥」查看用途。多条时选择本次保存的条目，切回表单可继续修改该连接。密钥只填服务器上的文件名，不能粘贴私钥。

升级前请备份并核对只读清单。字段名须与示例大小写一致，不允许重名字段。顶层应为数组，仅用表单配置时可省略文件或使用 `[]`。启动提示「授权来源清单格式无效」时，先在副本纠正格式、核对每条授权目标，再由部署人员更新挂载并重启。页面下载保留整份清单，保存主机只提交所选连接。

「下载清单」保留整份文件，包括各条目的标识和显示名称。「保存主机」仅提交所选连接与采集计划，沿用表单的授权范围和密钥限制。需要保留文件时请先下载。网页不会改写部署目录下的只读清单。

已有断点时，更换地址、端口、账号或任一文件路径会提示确认。确认后原主机移出列表并保留历史，新目标保持停用，启用后从头读取，可能重复告警。只更换密钥引用、轮转选项或采集计划会保留断点。

管理员可在主机列表点「删除主机」并确认。采集或连接测试排队中、执行中时，请等待结束后重试。删除会停止调度并释放绑定，保留已有批次、告警和采集记录。重新添加会从头读取，可能再次触发告警。若只想暂停并保留断点，请在详情里取消勾选「启用定时采集」并保存。

## 新建规则与按主机启用

管理员在「规则库」点「新建草稿」。可以从快捷示例开始，查看每个示例的统计范围和告警条件，再填写唯一的规则 ID 和名称。按次数统计适合密集登录失败，按不同值统计可发现同一 IP 尝试多个账号，按事件顺序检测可识别多次失败后成功登录。Nginx 示例包括不同路径返回 404 和集中出现服务错误。

表单与「编辑 JSON」共用一份内容。嵌套条件、集合和超出安全整数范围的取值请直接用 JSON 编辑。点「校验规则」核对触发条件，展开「沙箱试跑」选择数据集验证效果。保存草稿不会自动发布。分析员可通过「校验并试跑」验证候选规则，无法保存或发布。

在「规则库」的「主机规则」中选择主机和日志类型，勾选要运行的规则后点「保存主机规则」。同名主机的采集与补录共用设置，SSH 和 Nginx 分开保存。保存后只运行选中规则的最新发布版本，新增规则需手动勾选。取消全部勾选会暂停该主机这类日志的自动分析，采集仍会继续。更换主机名后请重新核对，复用原名会沿用该名称的设置。

未单独设置的主机沿用默认规则。默认启用 SSH 规则 R-001、R-003、R-004、R-005 v1。升级时仅在同来源有可用名额且没有同名草稿或发布版本时补装后三条规则，保留原有启停状态及历史快照。[其他规则样例](engine/testdata/rules/)可先在沙箱试跑，需发布并启用才会参与自动分析。

[飞书通知和投递恢复](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)为可选配置。使用 HTTPS 反向代理时，将 `NETSENTINEL_PUBLIC_ORIGIN` 设为浏览器实际使用的协议、主机和端口。勿提交密钥、会话、Webhook 地址、运行数据库或未脱敏日志。

## 角色与常用操作

桌面端可用侧栏顶部的箭头收起或展开导航，手机端点左上角菜单。侧栏分为监控与处置、检测分析、日志接入、系统管理。审计记录可直接打开，账号、飞书通知和日志数据管理位于系统设置中。顶栏提供角色常用入口，点头像查看权限说明、进入账号页、切换账号或退出当前账号。顶栏和登录页的月亮或太阳按钮可切换深浅模式。首次跟随系统，手动选择由浏览器记住。

页面可见时，服务端每 350 毫秒检查一次数据库变化，通知工作台按当前筛选重新读取。实际显示时间还受采集计划、批次处理、网络和查询耗时影响。切回标签页或恢复联网后自动重新同步。

工作台按 UTC 统计，支持今日、本周（从周一开始）、本月、本年。点击日历选择起止日期，点击时钟精确到秒，清空日历恢复全部时间。时间条件只影响指标、告警分布、任务执行和规则排名。待处置告警与来源状态保持独立刷新。工作台的“秒前成功”在可见时逐秒更新，由来源响应校准。刷新失败时请以错误提示和最近成功时间判断数据是否过期。点击排名中的规则编号可查全部时段的对应告警。

| 角色 | 顶栏快捷入口 | 可用操作 |
| --- | --- | --- |
| 管理员 | 采集失败、待审账号 | 包含分析员操作，另可管理主机、数据、任务、规则、账号和通知，转派及处置其他人的告警 |
| 安全分析员 | 待认领、我负责的 | 校验与试跑规则、手动复核、重跑已结束任务、认领告警和处置本人负责的告警 |
| 审计者 | 审计记录、投递记录 | 只读查看主机状态、数据与原文、已发布规则、任务、告警证据、处置历史、审计及投递记录 |

三种角色均可查看审计者可见的内容。行内和批量操作根据登录权限和条目状态显示。管理员在「管理任务」中删除单项任务，仅从列表移除它。要清除分析快照和关联结果，请核对[全量清除范围](#清除平台日志数据)。

## 切换账号

点击右上角头像 →「切换账号」→「登录其他账号」。登录成功后，原账号保持登录。再次点击「切换账号」即可在已登录的账号间选择。分析员和审计者也可从「账号与权限」切换、核对可用操作和查看个人记录。管理员在同一页面通过弹窗新建、编辑和审核账号。

每个标签页独立选定账号，刷新保留选择。切换后当前标签页返回工作台。可在第二个标签页打开工作台，选择另一个已登录账号，或登录新账号。每个浏览器配置文件最多同时登录 8 个账号，各会话自登录起有效 8 小时。

「退出当前账号」会撤销这个浏览器中该账号的会话，其他账号保持登录。使用同一浏览器配置文件的人可以切换到保留的账号。请只在个人设备上保留多账号，离开共享设备前逐个退出。

## 筛选和批量操作

点「筛选条件」打开查询弹窗，编号条件可在「按编号筛选」中填写。按回车应用，按 Escape 取消未提交的选择。点击已应用的条件可单独移除。筛选在分页前完成。数据集和告警按本页主机分组，可分别收起或展开，收起保留勾选。分析任务和审计记录按创建日期（UTC）分隔，同一天可能跨页。补录和手动复核从页面标题旁的按钮打开。勾选条目或全选本页后可以复制标识，切换查询或翻页会清空选择。批量按钮括号内显示符合操作条件的数量。

批量操作逐条提交。部分失败时，核对提示后点「仅重试失败项」，只会提交本页仍有权限、版本未变的失败项。离开本页或版本已变化的条目请单独核对。任务提示快照校验失败时，保留任务 ID 和摘要，联系管理员核对离线备份。历史结果和处置仍可追溯，系统会阻止用损坏快照重跑。

- 主机支持管理、重试和删除。管理员可在「管理数据集」删除数据集，或编辑数据集与任务的显示名称。改名保留来源、输入摘要和执行快照。
- 只有已结束的任务可以重跑或从列表移除。删除任务保留历史详情、统计和告警。已发布规则删除时停用，在范围中选择「已删除」可恢复并启用。删除草稿不影响已发布版本。
- 告警支持批量认领。账号支持批量启停，待审核申请需单独核对。审计、证据和投递历史保留原始记录。具体操作以当前角色和条目状态为准。

## 清除平台日志数据

管理员进入「系统设置」→「日志数据管理」，核对所有来源的数量，点「清除全部日志」，输入 `清除全部日志` 后点「永久清除」。操作无法撤销，需要保留历史时请先[离线备份](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

- **清除范围**　所有采集和补录的数据集（包括已从列表删除的）、本地原文、解析事件、采集和测试记录、分析任务、沙箱试跑、告警、证据、处置和关联投递。待发告警会取消，已送达的消息无法撤回。清除后可重新补录相同文件。
- **保留范围**　源服务器和 `lab-ssh` 上的日志不变。账号、规则、审计、通知设置、独立飞书测试、日志源主机与采集断点保留。定时采集继续读取尚未处理的内容，清除前的事件不再参与后续分析。若希望暂时保持空库，请先停用定时采集。
- **核对结果**　有任务未结束或范围变化时，等待结束并刷新后再确认。遇到超时先查看「审计」中的 `dataset.purge` 和当前数量。若提示原文清理未确认，检查存储权限，重启 API 后核对恢复结果。清除不会抹除备份，也不保证 SQLite 文件立即缩小。

## 配置与故障定位

| 配置项 | 生效位置与默认行为 |
| --- | --- |
| `NETSENTINEL_WEB_PORT` | Compose 的本机端口，默认 `8088` |
| `NETSENTINEL_ADDR`、`NETSENTINEL_DATA_DIR` | Go 进程默认 `127.0.0.1:8080`、`./data`。Compose 容器内固定为 `0.0.0.0:8080`、`/data` |
| `NETSENTINEL_PUBLIC_ORIGIN` | 精确到协议、主机和非默认端口，不带路径。未配置时仅接受回环主机的写入来源 |
| `NETSENTINEL_SOURCES_HOST_DIR`、`NETSENTINEL_SOURCES_DIR` | 前者由[采集覆盖配置](deploy/compose.sources.yml)只读挂载，后者由 Go 进程读取。不启用时可继续补录 |
| `NETSENTINEL_SOURCE_TARGETS` | 逗号分隔的 SFTP 目标范围，如 `192.0.2.10:22,[2001:db8::/64]:2222`。未设置时仅支持旧清单和待授权登记 |
| `NETSENTINEL_NOTIFICATION_KEY` | 飞书配置加密密钥，按[密钥说明](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)注入，独立于卷备份保存 |

根目录 `.env` 供 Compose 读取。直接启动 Go 时通过进程环境传入配置。出现故障时先看 `docker compose ps -a` 和 `docker compose logs --tail=60 migrate api web`。登录后可在工作台区分存储、目录、日志源和投递状态。API 错误携带的请求标识对应服务端 `request_id`。排障时只分享脱敏信息。

若提示迁移缺项或摘要变化，请核对源码版本和卷名，保留原卷，切勿手工修改迁移记录。服务兼容第 0012 号迁移已核实的 Windows 换行版本。

若服务日志提示“采集失败记录未提交”，按尝试 ID 核对存储空间、权限与 SQLite 状态。修复存储后重启单个 API 实例，核对中断记录和最后断点，再按需重试。

按[对应环境的说明](#停止服务)停止服务，保留数据卷供恢复。停机备份需同时保留数据库、原文及卷外部署配置，优先在独立空卷[验证恢复](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

## 文档导航

手动复核可使用该主机启用的规则，或选择已发布的历史版本并组合多条规则，操作与验证见[手动复核规则版本选择](Documentation/Implementation/WP-08_手动复核规则版本选择.md)。

[完整文档目录](Documentation/README.md) · [个人反思](Documentation/Reflections/README.md) · [团队迭代回顾](Documentation/Iterations/)

| 主题 | 入口 |
| --- | --- |
| 项目目标、团队与里程碑 | [项目章程](Documentation/Planning/项目章程.md) · [详细计划](Documentation/Planning/01_详细项目计划书.md) · [交付证据](Documentation/Delivery/README.md) |
| 需求与分析 | [SRS](Documentation/Requirements/SRS_v1.0.md) · [需求分析](Documentation/Requirements/需求分析规约_v1.md) · [追溯矩阵](Documentation/Requirements/追溯矩阵_v1.md) · [模型](models/README.md) |
| 系统设计 | [概要设计](Documentation/Design/概要设计规约_v1.md) · [数据库](Documentation/Design/数据库设计_v1.md) · [API 契约](Documentation/Design/API契约_v1.md) · [Web 设计](DESIGN.md) · [技术决策](Documentation/ADR/) |
| 功能实现 | [独立 Go 引擎](engine/) · [Go 服务与 SQLite](backend/) · [React 与 TypeScript](frontend/) · [部署](deploy/) |
| 测试与版本 | [人工演练](Documentation/Testing/manual/README.md) · [集成验收](Documentation/Testing/WP-17_v0.3集成验收.md) · [维护回归与性能对比](Documentation/Testing/WP-17_维护回归与性能对比.md) · [全栈复核与复验步骤](Documentation/Testing/WP-17_全栈维护复核.md) · [版本下载](https://github.com/Double-Cloth/NetSentinel/releases) |

## 开发验证

模块检查、依赖安装和 CI 要求见[贡献指南](CONTRIBUTING.md#ci-与本地验证)。人工演练使用真实 Web 操作，工程检查另行记录。

## 协作与发布

先建 [Issue](https://github.com/Double-Cloth/NetSentinel/issues)，纳入 [Project #4](https://github.com/users/Double-Cloth/projects/4)，再从功能分支提交 PR。通过 CI、解决讨论并取得其他成员的人工批准后合入 `main`。产品增量使用 `v0.1.0`、`v0.2.0`、`v0.3.0`，需求基线使用 `srs-v1.0.0`。候选需求与待评审材料见[规划目录](Documentation/Planning/)。
