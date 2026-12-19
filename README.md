# 星语 · AstraVox

星语是 Windows x64 小队语音软件，默认双人，可选四人或五人。每台游戏电脑各运行一个客户端，语音经自建 Windows 服务器中转。支持自由发言、按键发言和按音量触发的智能发言，可调节回声消除、降噪、输入增益和队友音量。切到后台后可用托盘和全局快捷键控制通话。

客户端 1.8.0 配合服务端 1.6.0 支持[离线消息和游戏组队码](CLIENT.md#小队聊天)。填写昵称和邀请码即可聊天，无需开启语音。任何持码者均可查看近期记录，服务器保留最近 7 天、最多 1,000 条，本机默认加密保留最近 100 条。

客户端 1.9.0 配合服务端 1.7.0 支持[在线文件直传](CLIENT.md#在线文件直传)。从「小队聊天」选择一名在线队友，对方同意后通过 WebRTC DataChannel 直传。文件不占用云服务器的中转带宽，不支持离线投递。

## 快速开始

### 1. 服务端部署
打开仓库的 [GitHub Releases](https://github.com/Mortal-Coder/AstraVox/releases)，下载 Duo-Server-{version}-Win64.zip 压缩包。解压后以管理员身份运行install.bat，输入IP，服务启动后会在目录中产生invite.txt文件（需要管理员权限打开），里面的内容就是客户端需要的房间邀请码，请妥善保管。
从旧版升级到 1.6.0 时请保留 server.json，升级后以管理员身份运行一次新版 install.bat，设置聊天数据库权限。详见[服务端说明](SERVER.md)。

### 2. 客户端
打开仓库的 [GitHub Releases](https://github.com/Mortal-Coder/AstraVox/releases)，下载 Duo-Client-{version}-Win64.zip 压缩包。
解压后运行Duo.exe，填入房间邀请码即可。
后续更新可以直接在客户端操作。

## 技术参考

- [Opus 及推荐码率](https://www.rfc-editor.org/rfc/rfc7587.html)
- [WebRTC 安全架构](https://www.rfc-editor.org/rfc/rfc8827.html)
- [Pion WebRTC](https://pkg.go.dev/github.com/pion/webrtc/v4)
- [媒体采集限制](https://developer.mozilla.org/en-US/docs/Web/API/MediaTrackConstraints)
- [Windows DPAPI](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata)
- [Windows Server 硬件要求](https://learn.microsoft.com/en-us/windows-server/get-started/hardware-requirements)
