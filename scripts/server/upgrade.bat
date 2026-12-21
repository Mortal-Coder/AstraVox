@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
if /i "%~1"=="check" goto check
if not "%~1"=="" goto usage
fltmc >nul 2>&1 || goto elevate
set "work=.astravox-update-%RANDOM%-%RANDOM%"
mkdir "%work%" || exit /b 1
copy /b /y "DuoServer.exe" "%work%\DuoServer.exe" >nul
if errorlevel 1 (
  rmdir /s /q "%work%"
  if not defined ASTRAVOX_NOPAUSE pause
  exit /b 1
)
rem Parse this entire block before the installer replaces upgrade.bat.
(
  "%CD%\%work%\DuoServer.exe" upgrade
  if errorlevel 1 (
    rmdir /s /q "%work%"
    if not defined ASTRAVOX_NOPAUSE pause
    exit /b 1
  )
  rmdir /s /q "%work%"
  if not defined ASTRAVOX_NOPAUSE pause
  exit /b 0
)
:check
"%~dp0DuoServer.exe" check
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%
:usage
echo Usage: upgrade.bat [check]
exit /b 2
:elevate
set "ASTRAVOX_SELF=%~f0"
powershell -NoProfile -ExecutionPolicy Bypass -Command "$q=[char]34; try { $p=Start-Process -FilePath $env:ComSpec -Verb RunAs -Wait -PassThru -ArgumentList ('/d /s /c ' + $q + $q + $env:ASTRAVOX_SELF + $q + $q); if ($null -eq $p) { exit 1223 }; exit $p.ExitCode } catch { [Console]::Error.WriteLine('Administrator permission is required; UAC was cancelled or unavailable.'); exit 1223 }"
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%