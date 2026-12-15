@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
if /i "%~1"=="check" goto check
if not "%~1"=="" goto usage
set "work=.astravox-update-%RANDOM%-%RANDOM%"
mkdir "%work%" || exit /b 1
copy /b /y "DuoServer.exe" "%work%\DuoServer.exe" >nul || exit /b 1
rem Parse this entire block before the installer replaces upgrade.bat.
(
  "%CD%\%work%\DuoServer.exe" upgrade
  if errorlevel 1 (
    del /q "%work%\DuoServer.exe"
    rmdir "%work%"
    if not defined ASTRAVOX_NOPAUSE pause
    exit /b 1
  )
  del /q "%work%\DuoServer.exe"
  rmdir "%work%"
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
