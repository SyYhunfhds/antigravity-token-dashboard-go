# Antigravity 额度计费扩展看板 — 第三方 Go 客户端 (GoFrame v2 + React 单文件版)

[![License: MITNC-1.1](https://img.shields.io/badge/License-MITNC--1.1_(Source--Available)-orange.svg)](LICENSE)

基于 **GoFrame v2**（`gf build` / `gcfg` / `gdb` / `glog` / `gf gen dao` / `gf gen ctrl`）+ **`samber/do/v2`** + **`creasty/defaults`** + **React 19 + Tailwind CSS v4** + **`//go:embed`** 构建的**第三方跨平台单文件客户端**。支持 **Windows / macOS / Linux** 六平台，前端 SPA、模型目录与定价配置全部编译进可执行文件，开箱即用，无需安装 Python 或 Node.js。

## 项目定位与兼容性说明

> [!IMPORTANT]
> 请在使用前确认本项目的定位与兼容边界，避免将其误认为公开原版的直接替代品：

1. **仅提供第三方客户端，不包含服务端实现**：
   - 本仓库只包含本地遥测采集、本地 Web 看板与系统托盘客户端，**不包含**家庭组遥测汇总与共享配额的远端服务端代码。
   - 仅查看**个人本机用量**时可完全离线运行；如需使用**家庭组汇总 / 共享额度**功能，需要自行连接对应分支作者维护的家庭组服务端（或自行部署兼容同套 `/v1/usage` 协议的服务端），并在设置页或 `config.yaml` 中填入服务端地址与证书。
2. **基于衍生分支重写，不保证兼容 GitHub 上最初公开的同名原版**：
   - 在 GitHub 上可以搜索到最初公开的同名项目 `antigravity-token-dashboard`，但本项目实际重写并对齐的是**另一位维护者在其基础上独立演进的衍生 Fork 分支**（额外扩展了家庭组汇总、多组切换、共享周期额度、订阅倍率等机制）。
   - 本项目**不保证**能与最初公开的 `antigravity-token-dashboard` 仓库在数据结构、配置或家庭组接口上保持兼容或直接互换；如果你希望使用最初公开原版，请直接前往原版仓库。

## 快速启动

### Windows（无黑框 + 系统托盘）
双击 `open_dashboard_go.bat` 即可自动选择 `windows_amd64` / `windows_386` 可执行文件静默启动（`-H=windowsgui` 无控制台窗口），自动打开浏览器访问 `http://127.0.0.1:18765/index.html`，并在系统托盘驻留图标。

右键托盘图标提供：
- **监听地址: `http://127.0.0.1:<port>`**（点击直接复制到剪贴板）
- **打开 Web 页面**（打开看板主页）
- **设置**（直达 Web 设置页 `/index.html#/settings`）
- **立即同步**（立即触发一次本地数据采集）
- **检查更新**（通过 GitHub Releases API 匿名检查并支持 SHA-256 校验更新）
- **退出**（优雅停止 HTTP 服务、同步调度器与托盘进程）

### macOS（Apple Silicon `arm64` & Intel `amd64`）
1. 在 Finder 中双击 `open_dashboard_go.command`（或在终端运行 `chmod +x open_dashboard_go.command && ./open_dashboard_go.command`），脚本会自动识别 M 系列 / Intel 架构并后台启动看板。
2. **Gatekeeper 提示处理**：首次运行如提示「无法验证开发者」，请右键点击 `open_dashboard_go.command` 选择「打开」，或在解压目录执行：
   ```bash
   xattr -dr com.apple.quarantine .
   ```
3. **从旧版 Python LaunchAgent 迁移**：若之前安装过 Python 版开机自启，建议先卸载旧服务以释放默认端口 `18765`：
   ```bash
   launchctl unload ~/Library/LaunchAgents/com.antigravity.token-dashboard.plist
   ```
4. **启用 macOS 原生顶部状态栏托盘图标（可选）**：
   - Windows 跨平台交叉编译的 macOS 二进制采用纯 Go（`CGO_ENABLED=0`），已完整包含 Web UI、设置热重载、家庭组同步与 LaunchAgent 开机自启，但不包含原生 Cocoa 菜单栏图标。
   - 如需在 Mac 顶部菜单栏显示原生托盘图标，在 Mac 源码目录执行 `./build_mac.sh` 即可自动使用 `CGO_ENABLED=1` 编译启用 Cocoa 状态栏托盘（内置 44x44 Retina 模板图标，自动适配浅色/深色菜单栏）。

### Linux
在终端执行：
```bash
chmod +x open_dashboard_go.sh
./open_dashboard_go.sh
```
脚本会自动识别 `linux_amd64` / `linux_386` 架构并在后台启动看板。

## 配置文件说明（遵循 GoFrame v2 `gcfg` 官方规范）

本程序**完全支持零配置启动**，并且**不使用环境变量配置**：
- 未放置任何 `config.yaml` 时，程序会自动通过 `creasty/defaults` 加载内置默认值正常启动，不会报错或输出告警。
- 如需自定义参数，可直接通过 Web 页面「设置」保存，或复制模板文件 `manifest/config/config.example.yaml` 到以下任意 GoFrame v2 官方 `gcfg` 默认搜索路径：
  1. `./config.yaml`（程序当前工作目录）
  2. `./manifest/config/config.yaml`
  3. `./config/config.yaml`
- 也可使用 GoFrame 官方命令行参数指定配置文件名或目录：
  ```bash
  # 指定配置文件名
  antigravity-dashboard --gf.gcfg.file=my-dashboard.yaml
  # 指定配置目录
  antigravity-dashboard --gf.gcfg.path=/path/to/configs
  ```
- **优先级**：显式传入的 CLI 参数（如 `--port`、`--interval`） > YAML 配置文件 > `creasty/defaults` 内置默认值。
- 在 Web 设置页保存配置后，**日志配置、同步周期、数据目录、家庭组 URL/CA 证书均会立即热重载**；仅修改 `server.port` 需重启生效。

### 完整 `config.yaml` 示例

```yaml
dashboard:
  server:
    port: 18765                # 本地回环监听端口 (1-65535)，修改后需重启生效
    interval_seconds: 60       # 自动同步周期（秒，最小 5）
    antigravity_dir: ""        # 留空默认使用 ~/.gemini/antigravity
  logger:
    path: ""                   # 日志输出目录，留空默认使用进程当前工作目录
    rotate_size_mb: 10         # 单文件轮转上限 (MB)
    rotate_expire_days: 7      # 日志保留天数
    rotate_backup_compress: 9  # Gzip 压缩级别 (0-9)
  telemetry:
    team_enabled: false                                    # 是否启用家庭组 HTTPS 同步（默认关闭）
    team_url: "https://your-team-server.example.com:8443"  # 家庭组上报与拉取地址（需对接兼容服务端）
    ca_file: "./certs/team_usage_ca.pem"                   # 自定义自签 CA PEM 路径，留空使用系统根证书
  update:
    enabled: true                                          # 是否启用 GitHub Releases 自动检查更新
    repo: "SyYhunfhds/antigravity-token-dashboard-go"      # Release 仓库 (owner/repo)
    check_interval_minutes: 360                            # 自动检查间隔（分钟，最小 15）
```

## 开机自启
- **Windows**：首次启动自动写入当前用户注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\AntigravityTokenDashboardGo`（可在网页右上角「… → 开机自启动」随时开关）。
- **macOS**：首次启动自动写入 `~/Library/LaunchAgents/com.antigravity.token-dashboard-go.plist`（可在网页右上角「… → 开机自启动」随时开关）。
- **Linux**：首次启动自动写入 `~/.config/autostart/antigravity-token-dashboard-go.desktop`（可在网页右上角「… → 开机自启动」随时开关）。

## 目录内容（`gf build` 六平台标准产物结构）
- `bin/windows_amd64/antigravity-dashboard.exe` — Windows 64 位单文件版（含系统托盘，无黑框）
- `bin/windows_386/antigravity-dashboard.exe` — Windows 32 位单文件版（含系统托盘，无黑框）
- `bin/darwin_arm64/antigravity-dashboard` — macOS Apple Silicon (M1/M2/M3/M4) 单文件版
- `bin/darwin_amd64/antigravity-dashboard` — macOS Intel 64 位单文件版
- `bin/linux_amd64/antigravity-dashboard` — Linux 64 位单文件版
- `bin/linux_386/antigravity-dashboard` — Linux 32 位单文件版
- `open_dashboard_go.bat` — Windows 启动脚本
- `open_dashboard_go.command` — macOS 启动脚本（双击可运行）
- `open_dashboard_go.sh` — Linux 启动脚本
- `build_mac.sh` — macOS 本机编译脚本（开启 `CGO_ENABLED=1` 原生菜单栏托盘）

## 本地构建
所有基础跨平台参数均配置在 `hack/config.yaml` 的 `gfcli.build` 节点中：
- 完整构建 React 前端 + 同步静态资源 + `gf build` 六平台产物 + 刷新发布包：
  ```powershell
  powershell -ExecutionPolicy Bypass -File .\build_all.ps1
  ```
- macOS 本机编译原生 Cocoa 菜单栏托盘版：
  ```bash
  ./build_mac.sh
  ```

## 常用命令行参数

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--port` | `18765` | 本地回环监听端口（覆盖 `config.yaml`） |
| `--interval` | `60` | 自动同步周期（秒，覆盖 `config.yaml`） |
| `--once` | `false` | 执行一次采集导出后退出（不启动托盘与 HTTP 服务） |
| `--no-open` | `false` | 启动时不自动打开浏览器 |
| `--antigravity-dir` | `~/.gemini/antigravity` | Antigravity 主数据目录 |
| `--state-dir` | `~/.antigravity-token-dashboard` | 主题、家庭组配置、共享配额状态目录 |
| `--disable-team` | `false` | 禁用家庭组 HTTPS 同步 |
| `--gf.gcfg.file` | `config.yaml` | GoFrame 官方配置文件名参数 |
| `--gf.gcfg.path` | 当前目录 / `manifest/config` | GoFrame 官方配置目录参数 |

## 许可证

本项目采用 **[MIT + No Capture License (MITNC-1.1)](LICENSE)**（源自 [the-shop/mitnc](https://github.com/the-shop/mitnc)，SPDX：`LicenseRef-MITNC-1.1`）发布：
- 除协议第 2 条定义的受限主体（Excluded Parties，例如在公众模型与特权/内部模型间实施不对称研究限制或 VIP 封闭门控的基础模型训练方及其采集/训练管线）外，所有个人与组织均享有与 MIT 协议同等的自由使用、修改、分发与商用权限。
- 因包含受限主体排除条款，本协议在 OSI 定义下属于 **Source-Available（源码可用）** 协议而非 OSI Open Source 协议。
- 上游致谢：本项目为基于 `antigravity-token-dashboard` 社区衍生分支协议独立重写的 GoFrame v2 + React 第三方单文件客户端，不含远端服务端实现，亦不保证与最初公开的同名上游仓库双向兼容。
