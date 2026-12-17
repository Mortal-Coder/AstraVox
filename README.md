# 星语 · AstraVox

星语（原名同频 Duo）是 Windows x64 小队语音软件，默认双人，可选四人或五人。每台游戏电脑各运行一个客户端，语音经自建 Windows 服务器中转。支持自由发言、按键发言和按音量触发的智能发言，可调节回声消除、降噪、输入增益和队友音量。切到后台后可用托盘和全局快捷键控制通话。

[客户端使用](CLIENT.md) · [服务端部署](SERVER.md) · [版本记录](CHANGELOG.md) · [发布流程](RELEASING.md) · [测试记录](TESTS.md)

## 快速开始

1. 打开仓库的 [GitHub Releases](https://github.com/Mortal-Coder/AstraVox/releases) 或 [Gitee 镜像](https://gitee.com/wq333/AstraVox/releases) 页面，在对应版本的 **Assets** 下载 Windows 压缩包。首次部署时按[服务端说明](SERVER.md)以管理员身份运行 install.bat 注册并启动 Windows 服务，将邀请码私下发给队友。仅双人模式可沿用服务端 1.0，四人模式需要服务端 1.1.0 或更新版本，五人模式需要服务端 1.4.0 或更新版本，升级时保留原 server.json。
2. 各台游戏电脑分别完整解压客户端，保持 Duo.exe 与 WebView2Loader.dll 在同一目录。启动 Duo.exe，测试麦克风，按需切换发言模式。初次启动默认为自由发言，按键发言默认使用 F8。
3. 所有人在左上角选择相同的「双人」「四人」或「五人」模式，使用同一邀请码加入房间。首位加入者决定本次容量，全部离开后可切换。关闭窗口默认收起到托盘并保持通话。结束通话请离开房间或从托盘退出。

请仅连接可信的服务器。每台客户端与服务端的链路分别加密，服务器参与语音转发。请勿把邀请码、配置、密钥或含有这些信息的截图贴到公开仓库或 Issue 中。客户端使用自有协议，无法直接加入 Mumble、YY 或 Discord 房间。

## Windows 服务

服务端 v1.3.0 起支持开机自动运行。旧版迁移请停止控制台并禁用自启动任务，备份原目录，完整解压新版服务端到原路径并保留 server.json，以管理员身份执行 install.bat。服务名为 AstraVoxServer。

日常使用 start.bat、stop.bat、restart.bat 和 uninstall.bat。在命令行运行 `upgrade.bat check` 仅检查，运行 `upgrade.bat` 有新版时自动升级。具体操作见[服务端部署](SERVER.md)。

## 多人通话

四人模式所有人都要使用 1.4.0 或更新的客户端。每位队友有独立的语音轨道、静音和发言提示。四人房可由两人或三人先开始通话。服务端在四人满房时最多同时转发 12 路语音，四人模式每人目标码率 20 kbps，双人仍为 32 kbps。

五人模式需要所有玩家使用客户端 1.6.0 或更新版本，服务端使用 1.4.0 或更新版本。五人房可由两人至四人先开始通话，满房最多同时转发 20 路语音，每人目标码率 16 kbps。房间未满时也可提前开始；第六人会被提示房间已满。旧版客户端可以继续使用双人、四人模式，但不能加入五人房。

## 游戏体验

- 「设置 → 游戏悬浮窗」可选完整名单或单头像简洁模式。预览和通话时均可将鼠标移到头像或卡片上，按住左键拖动。松手自动保存位置，移出自动锁定。默认用 Ctrl + Alt + O 开关。建议游戏使用无边框窗口模式。
- 点击队友头像调节个人音量或单独静音。点击自己的头像可选择形象或导入图片，默认仅自己可见。互看头像需要服务端 1.2.0 及以上和客户端 1.5.0 或更新版本，发送者需开启分享；客户端 1.6.0 新增的第五个内置形象需要服务端 1.4.0 及以上。

## 外观

点击主窗口右上角的太阳或月亮图标，或在「设置 → 外观与启动」切换亮色和暗色。可分别搭配薄荷、海蓝、鸢尾、樱粉或琥珀。默认使用暗色和薄荷配色，两个窗口同步显示并在下次启动时恢复。

## 在线升级

**仓库更名后，使用 v1.4.1 或更早版本的玩家请[手动下载一次客户端](https://github.com/Mortal-Coder/AstraVox/releases/latest)。** 从托盘退出旧版，完整解压新版后运行 Duo.exe。原设置和已保存的邀请码会保留。服务端无需因仓库改名而升级。

客户端更新检查和安装包下载优先使用官方 Gitee 镜像 `wq333/AstraVox`，该来源不可用或返回无效内容时自动改用 GitHub 的 `Mortal-Coder/AstraVox`。在「设置 → 版本更新」可以检查更新、更新并重启，或选择空闲时自动升级。默认仅检查并提醒，通话中不会自动升级。

从 v1.4.3 发起升级时，主窗口和设置页同步显示下载进度，校验通过后由 Windows 更新程序显示文件安装和重启进度。当前版本还会显示实时下载速度，切换更新来源时从零重新计时。从 v1.4.2 首次升级到 v1.4.3 时仍使用旧版更新界面。

## 构建

Windows x64 安装 Go 1.26.12 后，在项目目录运行 build.cmd。需要联网下载 go.mod / go.sum 中锁定的 Go 模块。结果位于 dist 目录，需一起复制 Duo.exe 和 WebView2Loader.dll，随软件分发时请保留 THIRD-PARTY.txt。前端资源由 go:embed 嵌入，无需 npm。构建时不包含任何房间私钥。build.cmd 默认生成客户端与加载器，运行 build.cmd all 时额外构建服务端并复制管理脚本。

在 Linux 或 macOS 的 Bash 环境可交叉编译。

```bash
go mod verify
go test -buildvcs=false ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o dist/Duo.exe ./cmd/client
cp runtime/WebView2Loader.dll dist/
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o dist/DuoServer.exe ./cmd/server
```

图标资源由 assets/Duo.ico 生成。两个 icon_windows_amd64.syso 均只含 Windows 资源。重建时在项目根目录分别运行以下两条命令。

```text
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico assets/Duo.ico -o cmd/client/icon_windows_amd64.syso
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico assets/Duo.ico -o cmd/server/icon_windows_amd64.syso
```

## 结构

- cmd/client/webview_windows.go 管理原生主窗口、独立设置窗口、Windows 消息循环、组合热键与 WebView2 生命周期。仅支持 amd64，使用 WebView2.h 基础 COM 接口。两个视图共用配置目录，分别限制在自己的本地页面。设置窗口在第一次打开时创建。
- runtime/WebView2Loader.dll 取自 Microsoft.Web.WebView2 1.0.3537.50 的 build/native/x64 目录，SHA-256 为 2f965e10aed3b356a408978a0e6d74eb86e3e722dd008fa9ad39f68884479e85。系统还需 WebView2 常青版运行时。详见 [微软部署说明](https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution)。
- cmd/client/tray_windows.go 和 desktop.go 处理托盘和按住键。发言与降音仅在需要时轮询选定键，不发送按键到云端。控制消息合并以兼容 1.0 服务器的频率限制。
- cmd/client/main.go 内嵌界面并在回环地址提供本地控制通道。校验 Origin、会话令牌与远端证书指纹。native_windows.go 处理 DPAPI 保存。非 Windows 测试宿主只在进程内存中模拟保存。
- ui/app.js 管理设备、音频图与 WebRTC。ui/gate.js 在 AudioWorklet 线程执行指数平滑、门限滞回、约 24 ms 的智能模式预缓冲、关麦延时和峰值保护。门控通过输出静音样本工作，不发送高频状态消息。耳返仅在本机测试图中分支。
- ui/features.js、prefs.js 和 settings.js 使用本地配置与 BroadcastChannel 同步两个窗口。启动自动加入默认关闭，音效单独合成和播放。
- cmd/server 使用 Pion 的 ICE Lite 与共享 UDP 端口，同一邀请码同一时间只允许一种房间容量。每个客户端只与服务器建立连接，服务器转发语音包并处理新旧发言者之间的 RTP 序号和时间戳。服务端无需声卡。信令走 TCP 48320，媒体走 UDP 48320。无 TCP 语音回退。
- internal/shared 包含邀请码格式与信令消息。邀请码中依次为版本、服务地址、证书 SHA-256 指纹、随机 256 位房间密钥。密钥不会传给其他玩家的客户端，玩家各自从受信渠道获取邀请码。
- tests/smoke.py、tests/squad.py 和 tests/five.py 在临时目录内运行本地回环测试，结束后关闭子进程。不要把运行过的服务端目录直接打包分享。

## 技术参考

- [Opus 及推荐码率](https://www.rfc-editor.org/rfc/rfc7587.html)
- [WebRTC 安全架构](https://www.rfc-editor.org/rfc/rfc8827.html)
- [Pion WebRTC](https://pkg.go.dev/github.com/pion/webrtc/v4)
- [媒体采集限制](https://developer.mozilla.org/en-US/docs/Web/API/MediaTrackConstraints)
- [Windows DPAPI](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata)
- [Windows Server 硬件要求](https://learn.microsoft.com/en-us/windows-server/get-started/hardware-requirements)
