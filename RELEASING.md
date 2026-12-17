# 维护 GitHub Releases 与 Gitee 镜像

`main` 用于日常提交。推送到主分支或向主分支发起 PR 时，只有 `release.json` 有变化才运行工作流；PR 只做检查，推送到主分支且检查通过后自动发布 `release.json` 中 `version` 对应的正式版。发布不依赖手工创建或推送 Git 标签。客户端默认启动时检查并提醒，也可选择空闲时自动升级。

## 准备版本

1. 在最新的 `main` 上完成修改与实机测试。修复问题递增补丁号，增加兼容功能递增次版本号，发布不兼容的变更递增主版本号。
2. 修改 [release.json](release.json) 的 `version` 和确有变更的组件号。只更新客户端时保留服务端版本。同步修改受影响的界面、文档和 [CHANGELOG.md](CHANGELOG.md)。
3. 新建 `releases/vX.Y.Z.md`，写明新增、修复、升级操作及服务端兼容性。对照 [v1.2.0](releases/v1.2.0.md)。仅在核实并替换 WebView2 加载器后更新其校验值。
4. 本地安装 Go 1.26.12、Node.js 与 Python 3。运行以下命令检查并打包。Windows 可将 python3 换为 py -3。若 dist/release 已有产物，请先移至其他目录。

```bash
go mod download
go mod verify
go test ./...
go vet ./...
node tests/audio.cjs
node tests/updates.cjs
python3 scripts/package.py
```

检查打包结果及 Windows 双机通话、托盘、热键、重连和升级兼容性。部署产生的文件必须留在仓库外。

## 在线升级兼容性

AstraVox 客户端 v1.6.1 起先读取 Gitee `wq333/AstraVox` 的最新正式版和 `SHA256SUMS.txt`，再从该版本下载安装包；Gitee 失败时回退 GitHub。旧版客户端仍按 GitHub 仓库 ID 1495682863 访问 `https://api.github.com/repositories/1495682863/releases/latest`。Gitee 与 GitHub 的仓库地址、附件名和同步工作流必须保持一致。仓库更名时请同步检查设置页及文档中的展示名称和公开链接。继续使用 Duo.exe、DuoServer.exe 及 Duo- 开头的压缩包文件名。

客户端从 release.json 嵌入 client 版本号。每次更新客户端都必须提高该字段，不能高于 version。后续版本应保持 `Duo-Client-vX.Y.Z-Win64.zip` 命名及现有五个文件的名称和目录结构。客户端会校验所选来源提供的 SHA-256、包大小和压缩包内容；回退时必须仍是检查阶段选中的同一个包。仅服务端变更时请保留原客户端版本号，避免触发客户端更新。发布后核对 GitHub 与 Gitee 的 latest 都指向目标正式版。

## 服务端升级兼容性

服务端 v1.4.1 起优先读取 Gitee `wq333/AstraVox` 的最新正式版及其 `SHA256SUMS.txt`，失败时回退 GitHub。旧版服务端仍读取本仓库 `releases/latest/download/SHA256SUMS.txt` 并解析重定向中的正式标签。两种来源都只接受该版本下唯一的 `Duo-Server-vX.Y.Z-Win64.zip`；更名时需同步检查服务端更新地址。清单保持小写 SHA-256、两个空格、文件名的格式。服务器程序的 version 子命令应输出与包名相同的版本号。压缩包结构变更前要先发布兼容旧文件清单的过渡版本。只升级服务端时保持 client 不变。

## 创建正式版本

1. 按「准备版本」修改 `release.json`、发布说明和文档，把改动一起提交到 `main`。`release.json` 的 `version` 是唯一发布版本号；推送包含该文件变化的提交会触发工作流，不需要另外创建或推送 `vX.Y.Z` 标签。以将来的 `1.2.1` 修复版为例，`release.json` 中应写 `"version": "1.2.1"`。
2. 在 **Actions → Windows build and release** 查看这次提交的运行。检查任务通过后，发布任务读取 `release.json` 的 `version`，按 `v1.2.1` 核对发布说明和打包结果，再以该版本创建 GitHub Release；对应的 Git 标签由 Release 流程创建，不参与触发和版本选择。
3. 如遇暂时网络故障，可在 **Actions → Windows build and release → Run workflow** 选择 `main` 手动重跑。手动运行同样只读取 `release.json` 的 `version`，不接受另一个版本号。若该版本已经发布，工作流会保留现有 Release 并跳过重复发布；要发布新内容，必须提高 `release.json` 的版本号后再次推送到 `main`。

本地只需提交并推送包含版本变更的 `main`，不要手动创建发布标签：

```bash
git status
git push origin main
```

工作流要求允许 GitHub Actions 运行，发布任务需要仓库内容写入权限。工作流校验 `release.json` 版本、更新说明和 DLL，构建两个包并生成 `SHA256SUMS.txt`。检查 Releases 中的三个附件，在 Windows 下载目录用 PowerShell 计算哈希值，与对应行逐一核对。

```powershell
Get-FileHash .\\Duo-*.zip -Algorithm SHA256
Get-Content .\\SHA256SUMS.txt
```

若需要修改已发布代码，请提高 `release.json` 的版本号并发布新补丁版本，保留旧 Release 与旧附件供回退。需要恢复客户端时退出程序，再完整解压上一个兼容版本。
