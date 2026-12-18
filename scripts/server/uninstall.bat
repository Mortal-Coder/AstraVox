@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
if not "%~1"=="" (
  echo Usage: uninstall.bat
  exit /b 2
)
rem The service manager waits for STOPPED before unregistering, all under
rem one lock. Do not run stop.bat separately or restart after uninstall.
echo Stopping and unregistering AstraVoxServer...
"%~dp0DuoServer.exe" uninstall
set "rc=%errorlevel%"
if "%rc%"=="0" (
  echo Done. Program files, configuration, invitation and chat data are retained.
) else (
  echo Uninstall failed. Check administrator rights and the service status.
)
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%
