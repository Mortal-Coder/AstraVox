@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
"%~dp0DuoServer.exe" install
set "rc=%errorlevel%"
if not defined ASTRAVOX_NOPAUSE pause
exit /b %rc%
