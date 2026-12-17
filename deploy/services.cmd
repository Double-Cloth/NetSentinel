@echo off
setlocal EnableExtensions DisableDelayedExpansion
pushd "%~dp0.." || exit /b 1
set "ProjectURL="
set "TestURL="
set "action=%~1"
set "target=%~2"
if not defined target set "target=project"
if not "%~3"=="" goto usage
if /i "%action%"=="start" goto run
if /i "%action%"=="stop" goto run
goto usage

:run
set "lab=-p netsentinel-lab -f deploy/lab/compose.yml"
set "test=-p netsentinel-test --env-file deploy/lab/test.env"
set "sources=-f compose.yml -f deploy/compose.sources.yml"
if /i "%target%"=="all" (
  call :workbench Project || goto failed
  goto test
)
if /i "%target%"=="test" goto test
if /i "%target%"=="lab" (
  call :simulator || goto failed
  goto success
)
if /i "%target%"=="sources" (
  call :workbench Project "%sources%" || goto failed
  goto success
)
if /i not "%target%"=="project" goto usage
call :workbench Project || goto failed
goto success

:test
if /i "%action%"=="start" (
  call :simulator || goto failed
)
call :workbench Test "%test%" || goto failed
if /i "%action%"=="stop" if /i "%target%"=="all" (
  call :simulator || goto failed
)
goto success

:simulator
setlocal
for %%v in (COMPOSE_FILE COMPOSE_PATH_SEPARATOR COMPOSE_PROFILES) do set "%%v="
if /i "%action%"=="stop" (
  docker compose %lab% stop || exit /b 1
  exit /b 0
)
set "hostRunning="
set "streamRunning="
for /f %%s in ('docker compose %lab% ps --status running --services') do (
  if "%%s"=="host" set "hostRunning=1"
  if "%%s"=="stream" set "streamRunning=1"
)
if not defined hostRunning (
  docker compose %lab% up -d --wait || exit /b 1
) else if not defined streamRunning (
  docker compose %lab% start stream || exit /b 1
)
echo Lab SFTP: 172.30.139.10:2222 ^(Docker network only^)
exit /b 0

:workbench
setlocal
if /i "%~1"=="Test" (
  for %%v in (COMPOSE_FILE COMPOSE_PATH_SEPARATOR COMPOSE_PROFILES NETSENTINEL_PUBLIC_ORIGIN NETSENTINEL_WEB_PORT NETSENTINEL_NOTIFICATION_KEY) do set "%%v="
)
if /i "%action%"=="stop" (
  docker compose %~2 down || exit /b 1
  exit /b 0
)
docker compose %~2 up -d --wait || exit /b 1
set "address="
for /f "tokens=*" %%a in ('docker compose %~2 port web 8080') do set "address=%%a"
if not defined address exit /b 1
endlocal & set "%~1URL=http://%address%/"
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
if defined TestURL echo Test: %TestURL%
set "result=0"
:finish
popd
setlocal EnableDelayedExpansion
rem 从资源管理器双击时保留窗口，方便查看地址或错误。
if [!cmdcmdline:~-3!]==[" "] pause
exit /b %result%
