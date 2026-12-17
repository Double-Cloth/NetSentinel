# 停止 NetSentinel

Windows 可直接使用 [stop.cmd](stop.cmd)。在 PowerShell 运行 `.\stop.cmd` 停止项目，`.\stop.cmd test` 只停止测试工作台。确认没有其他采集方后，用 `.\stop.cmd lab` 停止模拟主机。要停止两套工作台和模拟主机，可运行 `.\stop.cmd all`。

在仓库根目录执行 `docker compose ls` 核对项目，选择与[启动方式](start.md)一致的一组命令。以下操作保留命名卷、账号、原文和历史。不要添加 `-v`。如需离线备份，请先[停止写入并核对卷名](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)。

## 常规工作台

```sh
docker compose down
```

## 授权采集

保留启动时使用的 `NETSENTINEL_SOURCES_HOST_DIR` 设置。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml down
```

## 独立演练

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

按[独立演练](start.md#独立演练)恢复。旧版使用默认项目接入模拟主机的工作台仍需沿用原命令 `docker compose -f compose.yml -f deploy/compose.lab.yml down`，执行前务必确认该项目就是要停的工作台。

## 本地开发

先在运行 Vite 的终端按 Ctrl+C，再在运行 Go 服务的终端按 Ctrl+C。保留 `backend/data/`，下次按[本地启动](start.md#本地启动)继续使用。
