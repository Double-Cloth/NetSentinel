@echo off
setlocal
powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; $key=New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($key); 'NETSENTINEL_NOTIFICATION_KEY='+[Convert]::ToBase64String($key); if (![Console]::IsOutputRedirected -and ![Console]::IsInputRedirected) { [void][Console]::ReadKey($true) }"
exit /b %errorlevel%
