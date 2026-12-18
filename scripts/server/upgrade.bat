@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
if not "%~2"=="" goto usage
if /i "%~1"=="check" goto check
if not "%~1"=="" goto usage
set "work=.astravox-update-%RANDOM%-%RANDOM%"
mkdir "%work%" || goto setupfailed
copy /b /y "DuoServer.exe" "%work%\DuoServer.exe" >nul || (
  if exist "%work%\DuoServer.exe" del /q "%work%\DuoServer.exe"
  rmdir "%work%"
  goto setupfailed
)
set "before="
set "after="
for /f "delims=" %%V in ('.\%work%\DuoServer.exe version') do set "before=%%V"
if not defined before (
  del /q "%work%\DuoServer.exe"
  rmdir "%work%"
  goto setupfailed
)
rem Parse the whole block before the updater replaces this script. Use only
rem relative paths here so exclamation marks in the install path are safe.
setlocal EnableDelayedExpansion
(
  echo [1/2] Checking for updates. A verified update will stop the service automatically.
  rem The EXE owns the management lock, stop, backup, replacement and rollback.
  ".\%work%\DuoServer.exe" upgrade
  set "rc=!errorlevel!"
  if "!rc!"=="0" (
    rem Existing servers return 0 both for a successful install and for no update.
    for /f "delims=" %%V in ('.\DuoServer.exe version') do set "after=%%V"
  )
  del /q "%work%\DuoServer.exe"
  rmdir "%work%"
  if not "!rc!"=="0" (
    echo Upgrade failed. Check the message above and server.log.
  ) else if "!before!"=="!after!" (
    echo [2/2] No changes. Service state preserved.
  ) else if defined after (
    echo [2/2] Updated v!before! to v!after!. Ensuring the service is running.
    rem Repair chat permissions on the first upgrade from a pre-chat server.
    if exist "chat-data\chat.db" (
      ".\DuoServer.exe" start
    ) else (
      ".\DuoServer.exe" install
    )
    set "rc=!errorlevel!"
    if "!rc!"=="0" (
      echo Upgrade complete. AstraVoxServer is running.
    ) else (
      echo Startup failed. Check server.log and run install.bat as administrator.
    )
  ) else (
    echo Cannot verify the installed executable. Check the service status.
    set "rc=1"
  )
  if not defined ASTRAVOX_NOPAUSE pause
  exit /b !rc!
)
:check
"%~dp0DuoServer.exe" check
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%
:setupfailed
echo Cannot prepare the updater. Run as administrator from the server folder.
if not defined ASTRAVOX_NOPAUSE pause
exit /b 1
:usage
echo Usage: upgrade.bat [check]
exit /b 2
