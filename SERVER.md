# 同频 Duo 1.0 · Windows 云服务器

只需在云服务器部署一次。目标环境为 Windows Server 2016 或更新版本的 x64 系统，有可达的公网 IPv4，允许 TCP、UDP 使用同一外部端口。程序无需安装 Go、Node、Java、数据库或音频设备。1 核、1 Mbps 可以先试用，1 GB 总内存要看现有 Windows 的实际余量。桌面体验版建议至少 2 GB，系统若持续换页，优先加内存。

## 首次运行

1. 解压到专用且可写的文件夹，如 C:\DuoServer。限制此目录的访问权限，仅运行账号与管理员可读写。避免放到网站根目录、公共共享盘或同步目录。
2. 双击 DuoServer.exe，输入云厂商控制台显示的公网 IPv4，按 Enter。只填地址，不带协议、端口或斜线。云主机网卡显示内网 IP 时也应填对应的公网 IP。程序运行时请保留窗口。
3. 目录内自动出现 server.json 和 invite.txt。前者含证书私钥和房间密钥，只能保留在服务器。后者的一整行是进入房间的凭证，私下发给另一位玩家即可。不要发送整个服务端文件夹。
4. 在云厂商安全组或云防火墙添加两条入站规则，分别允许 TCP 48320 和 UDP 48320。两位玩家有固定公网 IP 时，建议把来源限制到这两个地址。若使用公网端口映射，两种协议均需同号映射。仅 TCP 代理无法中转音频。
5. 在服务器的 Windows 防火墙也放行同样的两条入站规则。可在程序所在文件夹打开管理员 PowerShell，检查下列命令后执行一次。若安全组已限制来源，仍建议 Windows 规则限定程序路径。

```powershell
$exe = (Resolve-Path .\DuoServer.exe).Path
New-NetFirewallRule -Name DuoVoiceTCP -DisplayName "Duo Voice TCP" -Program $exe -Direction Inbound -Protocol TCP -LocalPort 48320 -Action Allow
New-NetFirewallRule -Name DuoVoiceUDP -DisplayName "Duo Voice UDP" -Program $exe -Direction Inbound -Protocol UDP -LocalPort 48320 -Action Allow
```

6. 两台游戏电脑运行客户端，输入不同昵称，粘贴相同邀请码并加入。先用耳机交替说话，再同时说话，观察丢包和延迟。服务端显示 2/2、两位玩家都能听到对方才算公网验收完成。

## 日常使用

- 关闭服务器窗口会结束通话。再次启动时读取原配置，邀请码不变。远程桌面断开后，若系统注销了账号，程序也会退出。
- 希望开机常驻时，可先完成首次运行，关闭手动实例，在“任务计划程序”创建任务，选择“系统启动时”和“不管用户是否登录都要运行”。使用有权读写该目录的普通专用账号，操作为启动 DuoServer.exe，起始目录填程序目录，取消“运行时间超过指定时间就停止”。手动启动任务后重新试话。只运行一个实例。
- 需要看流量时，关闭原实例，在 PowerShell 中运行 `.\DuoServer.exe -stats`。有流量时每 5 秒显示 OUT 和 IN，统计含估算的 IPv4 与 UDP 头，未计 TCP 信令。OUT 是通常需要关注的云服务器出站带宽。
- 公网 IP 变更时，先停止程序，修改 server.json 的 IP 后重启并重新分发 invite.txt。如改 Port，需同步修改两侧的 TCP、UDP 防火墙规则和映射。
- 邀请码泄露时，立即停止程序，把 server.json 移至受保护的备份目录，重启生成新凭证，重新私发邀请码。仅删除 invite.txt 无法吊销旧邀请码。证书默认有效期十年，过期后同样更换。
- 停用时停止程序，删除对应的计划任务和云端两条规则。若按上面的命令创建了本地规则，可分别运行 `Remove-NetFirewallRule -Name DuoVoiceTCP` 和 `Remove-NetFirewallRule -Name DuoVoiceUDP`。

## 故障定位

| 现象 | 处理 |
|---|---|
| 连接不到服务器 | 检查服务进程和安全组。在游戏电脑 PowerShell 运行 `Test-NetConnection 公网IP -Port 48320`，把“公网IP”替换为服务器地址。此命令只检查 TCP。 |
| 信令成功，语音连不上 | 核实 server.json 中的公网地址、UDP 48320、安全组与端口映射。当前版本需要 UDP，可换手机热点交叉验证。 |
| 房间已满 | 先退出多开的窗口。网络突然中断时，旧席位可能保留约 18 秒，等其释放再加入。 |
| 证书不匹配 | 检查客户端和服务器时钟，向房主重新核对 invite.txt，确认来源可信。 |
| 开黑时断音 | 用 -stats 和云监控核对带宽。暂停服务器下载、远程桌面视频等负载，检查内存换页、丢包和机房线路。 |

## 隐私与范围

客户端通过邀请码固定服务器证书指纹，向该服务器建立 TLS 信令和独立的 WebRTC DTLS-SRTP 媒体连接。服务器能接触解密后的 Opus 包，随后重新加密转发给另一方，未实现双方端到端加密。程序没有录音、第三方统计、公共 STUN 和 TURN 服务。控制台会输出时间、连接数和错误，部分连接错误可能含来源 IP。只连接可信服务器，任何持有邀请码的人都能占用空位。此版本适合私人双人使用。
