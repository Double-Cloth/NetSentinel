@echo off
setlocal EnableExtensions DisableDelayedExpansion
pushd "%~dp0.." || exit /b 1
set "ProjectURL="
set "action=%~1"
set "target=%~2"
if not defined target set "target=project"
if not "%~3"=="" goto usage
if /i "%action%"=="start" goto run
if /i "%action%"=="stop" goto run
goto usage

:run
set "lab=-p netsentinel-lab -f deploy/lab/compose.yml"
set "options="
if /i "%target%"=="test" set "target=lab"
if /i "%target%"=="lab" (
  call :simulator || goto failed
  goto success
)
if /i "%target%"=="all" (
  set "options=-f compose.yml -f deploy/compose.lab.yml"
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

:workbench
if /i "%action%"=="stop" (
  docker compose %options% down || goto failed
  if /i "%target%"=="all" (
    call :simulator || goto failed
  )
  goto success
)
docker compose %options% up --build -d --wait || (
  docker compose %options% logs --tail=20 migrate 1>&2
  goto failed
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
docker compose %lab% up --build -d --wait || exit /b 1
set "console="
for /f "tokens=*" %%a in ('docker compose %lab% port stream 8090') do set "console=%%a"
if not defined console exit /b 1
echo lab-ssh Web: http://%console%/
echo lab-ssh user: lab
echo lab-ssh Web password ^(reused after restart, keep private^):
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
