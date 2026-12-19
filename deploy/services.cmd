@echo off
setlocal EnableExtensions DisableDelayedExpansion
pushd "%~dp0.." || exit /b 1
set "ProjectURL="
set "action=%~1"
set "target=%~2"
if not "%~3"=="" goto usage
if /i "%action%"=="start" goto run
if /i "%action%"=="stop" goto run
goto usage

:run
set "lab=-p netsentinel-lab -f deploy/lab/compose.yml"
set "labOptions=-f compose.yml -f deploy/compose.lab.yml"
set "options="
if /i "%target%"=="test" goto simulatorOnly
if /i "%target%"=="lab" goto simulatorOnly
rem 按 Compose 解析出的项目名称隔离接入选择，容器被移除后仍能恢复。
set "projectName="
for /f "tokens=2" %%p in ('docker compose config ^| findstr /b "name: "') do set "projectName=%%p"
if not defined projectName goto failed
set "marker=.lab-access-%projectName%"
if not defined target goto current
if /i "%target%"=="all" (
  set "options=%labOptions%"
  if /i "%action%"=="start" (
    call :simulator || goto failed
  )
  goto workbench
)
if /i "%target%"=="sources" (
  set "options=-f compose.yml -f deploy/compose.sources.yml"
  goto workbench
)
if /i not "%target%"=="project" goto usage
goto workbench

:simulatorOnly
set "target=lab"
call :simulator || goto failed
goto success

:current
rem 仅沿用当前工作台已有的演练授权。独立模拟主机的运行状态不代表授权。
set "checked="
for /f "delims=" %%m in ('docker compose ps --all --no-trunc --format "{{range split .Mounts \"^,\"}}{{println .}}{{end}}" api ^&^& echo checked') do (
  if "%%m"=="checked" set "checked=1"
  if "%%m"=="netsentinel-lab_sources" set "options=%labOptions%"
)
if not defined checked goto failed
if exist "%marker%" set "options=%labOptions%"
if not defined options (
  set "target=project"
  goto workbench
)
if /i "%action%"=="stop" (
  rem 保留 API 容器的挂载信息供下次启动识别，不操作独立模拟主机。
  docker compose %options% stop || goto failed
  goto success
)
echo Keeping lab-ssh access. Use start.cmd project to disconnect.
rem 仅确保已授权的只读主机就绪，不启动模拟台或开启日志生成。
cmd /d /c docker compose %lab% up -d --wait host || goto failed

:workbench
if /i "%action%"=="stop" (
  if /i "%target%"=="all" (
    docker compose %options% stop || goto failed
    call :simulator || goto failed
    goto success
  )
  docker compose %options% down || goto failed
  goto success
)
cmd /d /c docker compose %options% up --build -d --wait || (
  docker compose %options% logs --tail=20 migrate 1>&2
  goto failed
)
if "%options%"=="%labOptions%" (
  >"%marker%" echo lab-ssh
  if not exist "%marker%" goto failed
) else (
  if exist "%marker%" del /q "%marker%"
  if exist "%marker%" goto failed
)
set "address="
for /f "tokens=*" %%a in ('docker compose %options% port web 8080') do set "address=%%a"
if not defined address goto failed
set "ProjectURL=http://%address%/"
if /i "%target%"=="project" echo Standard mode: to collect lab-ssh logs, run start.cmd all.
goto success

:simulator
setlocal
for %%v in (COMPOSE_FILE COMPOSE_PATH_SEPARATOR COMPOSE_PROFILES) do set "%%v="
if /i "%action%"=="stop" (
  docker compose %lab% stop || exit /b 1
  exit /b 0
)
rem 重复启动也要换新密码，仅强制重建模拟台，保留主机和采集密钥。
cmd /d /c docker compose %lab% up --build -d --wait host || exit /b 1
cmd /d /c docker compose %lab% up --build -d --wait --no-deps --force-recreate stream || exit /b 1
set "console="
for /f "tokens=*" %%a in ('docker compose %lab% port stream 8090') do set "console=%%a"
if not defined console exit /b 1
echo lab-ssh Web: http://%console%/
echo lab-ssh user: lab
echo lab-ssh Web password ^(new on each launch, keep private^):
docker compose %lab% exec -T stream cat /run/lab-password || exit /b 1
echo lab-ssh SFTP: 172.30.139.10:2222 ^(Docker network only^)
if /i "%target%"=="lab" echo To connect the workbench to lab-ssh, run start.cmd all.
exit /b 0

:usage
echo Usage: start.cmd or stop.cmd [project^|test^|all^|sources^|lab] 1>&2
set "result=2"
goto finish
:failed
echo NetSentinel %action% failed. Check Docker Desktop and the messages above. 1>&2
set "result=1"
goto finish
:success
if defined ProjectURL echo Project: %ProjectURL%
set "result=0"
:finish
popd
setlocal EnableDelayedExpansion
rem 从资源管理器双击时保留窗口，方便查看地址或错误。
if [!cmdcmdline:~-3!]==[" "] pause
exit /b %result%
