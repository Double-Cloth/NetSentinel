# 启动 NetSentinel

Windows 可直接使用 [start.cmd](start.cmd)。在 PowerShell 运行 `.\start.cmd` 启动项目，`.\start.cmd test` 启动模拟主机和独立测试工作台，`.\start.cmd all` 同时启动两套环境。脚本等待 Compose 就绪后显示实际访问地址。首次使用仍需按下文分别创建管理员。更多参数见[脚本说明](README.md#compose-启动)。

从仓库根目录选择一种环境。已有部署沿用原项目名、配置文件和卷。停止方法见 [stop.md](stop.md)。

| 场景 | 入口 | 默认端口 |
| --- | --- | --- |
| 补录文件 | [常规工作台](#常规工作台) | 8088 |
| 定时采集真实授权日志 | [授权采集](#授权采集) | 8088 |
| 独立测试服务与模拟日志 | [独立演练](#独立演练) | 18088 |
| 修改前后端代码 | [本地启动](#本地启动) | 5173、8080 |

## 常规工作台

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

**第三步，登录工作台。** 打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)，用 `admin` 和刚设置的密码登录。在「服务状态」确认 API 服务、SQLite 存储和运行目录均为「就绪」。新库还没有日志，可以先用[合成样例](README.md#浏览器人工测试)演练。

### 以后每次启动

在原项目目录使用相同配置。脚本和以下命令都会从本地源码构建，Docker 可复用内容未变的构建层。构建失败时请检查错误，原有服务仍可访问不代表更新成功。

```sh
docker compose up --build -d --wait
```

打开[工作台](http://127.0.0.1:8088)，继续使用原账号。服务已运行时直接访问即可。无需重复初始化管理员。

更新源码前先[停机](stop.md)并[备份数据卷](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)，再按首次启动命令重新构建。另见[版本回滚](Documentation/Implementation/WP-18_版本回滚演练.md)。

## 授权采集

先按[部署配置](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)设置仓库外的 `NETSENTINEL_SOURCES_HOST_DIR`。此模式沿用常规工作台的数据，每次启动执行下列命令。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml up --build -d --wait
docker compose -f compose.yml -f deploy/compose.sources.yml ps -a
```

空库按[首次启动](#首次启动)初始化，将命令中的 `docker compose` 换成 `docker compose -f compose.yml -f deploy/compose.sources.yml`。登录后[登记来源并测试连接](README.md#接入授权日志源)。

## 独立演练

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

登录[测试工作台](http://127.0.0.1:18088)，按[模拟主机手册](deploy/lab/README.md#登记主机并确认首次采集)绑定 `lab-ssh`，或使用[人工测试日志](Documentation/Testing/manual/README.md)补录。演练后按[停止步骤](stop.md#独立演练)关闭服务。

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
