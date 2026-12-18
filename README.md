# 星语 · AstraVox

星语是 Windows x64 小队语音软件，默认双人，可选四人或五人。每台游戏电脑各运行一个客户端，语音经自建 Windows 服务器中转。支持自由发言、按键发言和按音量触发的智能发言，可调节回声消除、降噪、输入增益和队友音量。切到后台后可用托盘和全局快捷键控制通话。

客户端 1.7.0 和服务端 1.5.0 起支持[小队聊天](CLIENT.md#小队聊天)。语音房内可以互发文字和游戏组队码，点击消息旁的「复制」即可粘贴到游戏。服务端不保存聊天历史。客户端 1.7.1 起默认按房间在本机加密保存最近 100 条记录，可在「小队聊天」中关闭或清空。

## 快速开始

### 1. 服务端部署
打开仓库的 [GitHub Releases](https://github.com/Mortal-Coder/AstraVox/releases)，下载 Duo-Server-{version}-Win64.zip 压缩包。解压后以管理员身份运行install.bat，输入IP，服务启动后会在目录中产生invite.txt文件（需要管理员权限打开），里面的内容就是客户端需要的房间邀请码，请妥善保管。
后续更新先运行stop.bat停止服务，再运行upgrade.bat更新服务，最后start.bat启动服务就完成了。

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
