@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
fltmc >nul 2>&1 || goto elevate
"%~dp0DuoServer.exe" uninstall
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%
:elevate
set "ASTRAVOX_SELF=%~f0"
powershell -NoProfile -ExecutionPolicy Bypass -Command "$q=[char]34; try { $p=Start-Process -FilePath $env:ComSpec -Verb RunAs -Wait -PassThru -ArgumentList ('/d /s /c ' + $q + $q + $env:ASTRAVOX_SELF + $q + $q); if ($null -eq $p) { exit 1223 }; exit $p.ExitCode } catch { [Console]::Error.WriteLine('Administrator permission is required; UAC was cancelled or unavailable.'); exit 1223 }"
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%