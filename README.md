# Antigravity 额度计费扩展看板 — 第三方 Go 客户端 (GoFrame v2 + React 单文件版)

[![License: MITNC-1.1](https://img.shields.io/badge/License-MITNC--1.1_(Source--Available)-orange.svg)](LICENSE)

基于 **GoFrame v2**（`gf build` / `gcfg` / `gdb` / `glog` / `gf gen dao` / `gf gen ctrl`）+ **`samber/do/v2`** + **`creasty/defaults`** + **React 19 + Tailwind CSS v4** + **`//go:embed`** 构建的**第三方跨平台单文件客户端**。支持 **Windows / macOS / Linux** 六平台，前端 SPA、模型目录与定价配置全部编译进可执行文件，开箱即用，无需安装 Python 或 Node.js。

## 项目定位与上游兼容性说明

> [!IMPORTANT]
> 本项目为**第三方跨平台单文件客户端**，不包含远端服务端实现。使用前请先了解本项目与 GitHub 同名公开原版及社区衍生分支的对接与兼容边界：

1. **纯离线个人看板（所有 Antigravity 用户开箱即用）**：
   - 默认关闭家庭组同步（`team_enabled: false`），直接以只读方式（`mode=ro`）读取本机 `~/.gemini/antigravity`（及 `-cli` / `-ide`）SQLite / Protobuf 遥测数据，并通过本机语言服务 Connect-RPC 获取实时配额；**无需任何远端服务端**即可完整使用个人用量、配额追踪、调用明细与模型价格折算功能。
2. **家庭组 / 多组汇总功能（不含服务端，需对接兼容服务端）**：
   - 本仓库**不包含**家庭组汇总与共享额度的远端服务端代码。
   - 如需使用家庭组用量汇总、共享周期配额、成员配色、跨组只读切换与全组汇总，必须连接维护者 `MengLeiFudge` 的衍生分支（`MengLeiFudge/antigravity-token-dashboard`）所提供的家庭组服务端（或自行实现兼容同套 `/v1/usage` 协议的服务端），并在 Web「设置」页、`config.yaml` 或 `agteam://` 连接串中配置服务端地址与 CA 证书。
3. **与 GitHub 公开原版 [`Eneasf/antigravity-token-dashboard`](https://github.com/Eneasf/antigravity-token-dashboard) 的关系**：
   - 最初在 GitHub 上公开的同名原版 `Eneasf/antigravity-token-dashboard`（MIT）是**纯本地离线**的 Python 遥测看板与 macOS Swift `AntigravityBar` 菜单栏应用，**其本身并不包含任何远端家庭组服务端或 `/v1/usage` 协议**。
   - 本项目重写并持续对齐的是 `MengLeiFudge/antigravity-token-dashboard` 衍生分支的界面与同步协议（日常特性回迁 PR 亦仅面向该衍生分支）。与最初公开原版之间仅共享相同的 Antigravity 本机数据源，**不保证**在界面模块、配置文件、状态文件（如 `~/.antigravity_quota_status.json`）或扩展功能上双向兼容或直接互换。

### 功能与服务端对接兼容性一览

| 功能模块 | 本项目（`SyYhunfhds` Go 客户端） | 公开原版（`Eneasf`） | 衍生分支（`MengLeiFudge`） | 兼容与对接说明 |
| :--- | :---: | :---: | :---: | :--- |
| **本机 SQLite / Protobuf 遥测读取** | ✅ 只读解析 | ✅ 只读解析 | ✅ 只读解析 | 三者读取同一套 Antigravity 本机运行库，完全独立无冲突 |
| **本机语言服务 RPC 实时配额** | ✅ 支持 | ✅ 支持 | ✅ 支持 | 均直连本机语言服务；本项目不读写原版 `~/.antigravity_quota_status.json` |
| **纯离线个人看板** | ✅ 开箱即用 | ✅ 原生支持 | ✅ 支持 | 无需任何远端服务端即可离线使用 |
| **家庭组 `/v1/usage` 同步**（共享配额、`cycle_splits`、成员配色、多组切换/全组汇总） | ✅ 客户端兼容（不含服务端） | ❌ 无此功能（纯本地） | ✅ 含完整服务端与客户端 | **仅可对接 `MengLeiFudge` 服务端或同协议自建服务端**，与 `Eneasf` 原版无服务端互通 |
| **本地家庭组状态文件互通**（`team-usage.db` / `shared_quota.json`） | ✅ 共用同一目录格式 | ❌ 不适用 | ✅ 原生格式 | 与 `MengLeiFudge` 客户端无缝共享 `~/.antigravity-token-dashboard` |
| **模型目录与订阅倍率费率** | ✅ 内嵌 + 兼容动态目录缓存 | ✅ 本地 `models.json` / `pricing.json` | ✅ 仓库配置 + 服务端动态目录 | 对齐 `MengLeiFudge` 订阅倍率与动态目录，不读取原版外部 `config/pricing.json` |
| **原版专属模块**（Swift `AntigravityBar`、What-If 模拟器、Swarm DAG、Git 分支归因） | ❌ 未移植 | ✅ 原生支持 | ⚠️ 已精简/部分保留 | 如需这些原版专属模块，请直接使用 `Eneasf` 公开原版 |
| **开机自启与自动更新** | ✅ 三端自启 + GitHub Releases 更新 | macOS `launchd` / 无自动更新 | Win/Mac 自启 + 私有服务更新 | 各自独立；与 Python 版同用 `18765` 端口时需先停用旧版自启 |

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

### Android 移动端只读看板（APK）
- **安装方式**：在 GitHub Releases 页面直接下载 `antigravity-dashboard-<version>-android.apk` 并安装（Android 8.0+ / API 26+，体积约 1.5 MB）。
- **一行连接串快速接入**：
  1. 在桌面端 Web「设置 → 家庭组快速接入」点击「生成并复制分享连接串」得到 `agteam://...`。
  2. 在手机上直接点击 `agteam://...` 链接唤起 App，或在首次打开的引导页 /「设置」页粘贴连接串一键导入服务端地址、自定义 CA 证书与推荐家庭组。
- **严格只读隐私保证**：移动端仅向家庭组服务端发送只读 `GET /v1/usage`（支持 Gzip、ETag `304` 与增量游标），**绝不发送 `POST /v1/usage`**，不调用任何 Google API，也不修改任何成员昵称/配色或归属组。
- **本地构建 APK**（纯 Android SDK，无需 Gradle / Maven 网络下载）：
  - Windows：`powershell -ExecutionPolicy Bypass -File .\build_android.ps1`
  - Linux / macOS：`./build_android.sh`（需设置 `ANDROID_HOME` 并安装 `platforms;android-34+`、`build-tools;34+` 与 JDK 17+）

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
- 上游致谢：本项目为基于 `MengLeiFudge/antigravity-token-dashboard`（衍生自 MIT 协议公开原版 [`Eneasf/antigravity-token-dashboard`](https://github.com/Eneasf/antigravity-token-dashboard)）的界面与 `/v1/usage` 同步协议独立重写的 GoFrame v2 + React 第三方单文件客户端，不含远端服务端实现，亦不保证与最初公开原版双向兼容。
