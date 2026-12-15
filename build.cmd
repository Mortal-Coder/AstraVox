@echo off
setlocal
cd /d "%~dp0"
set "GOOS=windows"
set "GOARCH=amd64"
set "CGO_ENABLED=0"
if not exist dist mkdir dist
go mod download || exit /b 1
go mod verify || exit /b 1
go test -buildvcs=false ./... || exit /b 1
go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o dist\Duo.exe ./cmd/client || exit /b 1
copy /y runtime\WebView2Loader.dll dist\WebView2Loader.dll || exit /b 1
if /i not "%~1"=="all" exit /b 0
go build -buildvcs=false -trimpath -ldflags="-s -w" -o dist\DuoServer.exe ./cmd/server || exit /b 1
copy /y scripts\server\*.bat dist\ >nul || exit /b 1
echo Built dist\Duo.exe and dist\DuoServer.exe
