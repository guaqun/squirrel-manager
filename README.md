<div align="center">
  <img src="resources/icon.png" width="128" alt="鼠管家图标">
  <h1>鼠管家 · Squirrel Manager</h1>
  <p>简体中文 | <a href="README.en.md">English</a></p>
</div>

基于 [MyGo](https://github.com/egoist/mygo)（`mygo/ui` Native UI）构建的 macOS 原生桌面应用，用于管理 **鼠须管（Squirrel / Rime）** 输入法与 **雾凇拼音（rime-ice）** 的全生命周期：从零安装、安全更新词库、图形化改配置、管理自定义短语、快照回滚、多端词库同步与部署验证。

> **它不是输入法本身**，不接管键盘输入、不碰候选窗渲染，只做输入法管理器。非官方项目，与鼠须管 / Rime / 雾凇拼音官方无关。
> 网络访问仅限 GitHub（雾凇官方仓库）、Homebrew，以及用户自行配置的 S3/WebDAV 同步端点；无遥测、无账号、无自有云服务。

## 下载安装（macOS arm64）

Homebrew 安装（推荐）：

```bash
brew install --cask guaqun/tap/squirrel-manager
```

或到 [Releases](https://github.com/guaqun/squirrel-manager/releases) 下载最新版
`squirrel-manager-*-arm64.dmg`，打开后把 `鼠管家.app` 拖入「应用程序」。

本应用未做 Apple 签名公证，从浏览器下载会带隔离标记，首次打开可能提示
「已损坏」或无法验证开发者。拖入「应用程序」后在终端执行一次：

```bash
sudo xattr -dr com.apple.quarantine "/Applications/鼠管家.app"
```

然后正常打开即可。没装鼠须管也没关系，应用内有四步向导带你装好。

Windows / Linux 暂未提供预编译包，尚未实机测试，请自行从源码构建测试。

## 截图

![总览与健康检查](docs/screenshots/overview.png)

![方案与词库](docs/screenshots/schemas.png)

![输入设置](docs/screenshots/input.png)

![我的词](docs/screenshots/phrases.png)

![外观与按键](docs/screenshots/appearance.png)

![应用规则](docs/screenshots/apprules.png)

![备份与同步](docs/screenshots/backup.png)

![设置](docs/screenshots/settings.png)

## 平台支持状态

| 平台 | 输入法前端 | 状态 |
|---|---|---|
| macOS (arm64, 13+) | 鼠须管 (Squirrel) | ✅ 日常使用，实机验证 |
| macOS (Intel) | 鼠须管 (Squirrel) | ⚠️ 源码可构建，暂未实机验证 |
| Windows | 小狼毫 (Weasel) | 🗓 规划中（已预留 `internal/platform` 平台抽象层） |
| Linux | fcitx5-rime | 🗓 规划中 |

## 为什么做（与「裘钟 · Rime Desktop」的差异）

[裘钟 · Rime Desktop](https://github.com/oodzchen/rime-desktop) 在图形化改配置与方案下载上做得很好，但明确不负责安装 Rime 本体，也没有快照回滚与部署结果验证。

**鼠管家的差异化** = **从零装好 + 安全更新 + 出事能回滚 + 部署结果可验证**：
1. **首次上手四步向导**：安装鼠须管 → 引导并检测系统输入源（Carbon TIS）→ 安装雾凇拼音 → 重新部署并验证生效。
2. **不清空目录的安全升级**：雾凇更新走暂存目录浅克隆与白名单对比复制，绝不清空 `~/Library/Rime/`，不破坏已有 `.git/`，所有个人补丁、短语与用户词库全程受保护。
3. **破坏性操作前自动快照**：更新前、恢复前、改同步配置前自动打快照；若更新后部署验证失败，顶部横幅提供「一键回滚到更新前快照」。
4. **三态部署验证**：执行 `Squirrel --reload`（并发送立即送达通知）后轮询 `build/*.yaml`、`build/*.bin` 与 `user.yaml`，同时扫描新增鼠须管 ERROR 日志，区分「成功 / 未检测到变化 / 失败」。

## 核心功能

- **总览与健康检查（Doctor）**：8 项卡片式检查（鼠须管版本与 Homebrew 新版检查、系统输入源、Rime 目录与雾凇、补丁 YAML 语法与结构/重复键行号定位、部署状态、词库同步、短语与用户词库、`trash/` 异常残留）。
- **方案与词库**：雾凇拼音 `git ls-remote` 检查更新、暂存下载与变更计划确认、安全复制升级与更新报告；已安装方案勾选启用与排序（写入 `default.custom.yaml → schema_list`）；词库与脚本构成统计。
- **输入设置**：每页候选数（3–10）、左/右 Shift 切中英文行为、动态解析当前方案开关（写入前自动复核下标防错位）。
- **我的词（自定义短语）**：自动跟随 `custom_phrase/user_dict` 别名；搜索、增删改（删除二次确认）、同词同编码重复定位、批量粘贴导入、导出 txt；完整保留注释、空行、额外列与 CRLF/LF 行尾。
- **外观与按键**：主题画廊内置 10 套浅/深配对预设（奶油橙、清透蓝、抹茶玉、樱花粉、紫雾、石墨、北欧霜、沙丘、Catppuccin、朱砂墨），卡片预览一键应用；自定义配色编辑器逐项取色（含透明度）、排版细项（字体、字号、圆角、边框、间距、横竖排）、壁纸取色生成配色、主题 YAML 导入导出。仅管理 `squirrel_manager_light` / `squirrel_manager_dark` 托管块，绝不修改或删除自有主题，支持浅/深自有主题独立切回；实时近似候选条预览；按 App 默认中/英文规则（支持常用应用一键配置与选择 `.app` 自动读取 `CFBundleIdentifier`）。
- **备份与同步**：
  - 配置快照（自动排除大词库与 >2MB 未知文件，保留 `lua/` / `opencc/` 小脚本，支持查看详情与排除清单）与完整快照（含 `*.userdb`，运行中强提示一致性风险且恢复时拦截运行中覆盖）。
  - 三种同步方式：**本地目录 / 本机网盘**（自动探测推荐 iCloud Drive、坚果云、OneDrive、Dropbox、Syncthing）、**S3**（Go 原生 `minio-go`，兼容 R2 / OSS / COS / MinIO）、**WebDAV**（标准 HTTP `PROPFIND`/`MKCOL`/`GET`/`PUT`）；S3/WebDAV 凭证通过 macOS Security.framework 原生 API 存入钥匙串，绝不落明文、不进进程命令行参数。

## 安全模型（文件分类）

所有配置修改均只写入补丁层（`*.custom.yaml`，通过 `yaml.Node` 树定点改键、保留注释与未知键、软链解析后原子替换，并带外部修改冲突检测），永不直接改写上游文件：

| 类别 | 匹配规则 | 上游更新时 | 配置快照时 |
|---|---|---|---|
| 上游文件 | 雾凇 manifest 清单内文件 | 可覆盖 / 过期可删除 | 仅备份变更项（供回滚） |
| 个人补丁 | `*.custom.yaml` | 永不覆盖、永不删除 | 必须备份 |
| 自定义短语 | `custom_phrase*.txt` | 永不覆盖、永不删除 | 必须备份 |
| 用户词库 | `*.userdb/` | 永不触碰 | 仅完整快照备份 |
| 状态文件 | `user.yaml`、`installation.yaml` | 不覆盖 | 必须备份 |
| 生成文件 | `build/` | 不写、不删（只读校验） | 不备份 |
| 未知文件 | 以上皆非（含 `.git/`） | 不覆盖、不删除（保留） | 小文件备份（排除 `.git/` 与 >2MB） |

## 环境要求

- **macOS 13+**（arm64 实机验证；Intel 源码可构建）
- **Go** `1.27.4+`（源码构建时，带 Xcode Command Line Tools）
- （可选）MyGo CLI，打包 `.app` / `.dmg`：
  ```bash
  go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
  ```

## 运行与打包

```bash
go run .          # 直接运行
mygo build        # 打包原生安装包（macOS .app/.dmg），产物在 build/
```

开发调试可用环境变量指定副本目录，避免影响日常使用的输入法配置：

```bash
cp -R ~/Library/Rime /tmp/rime-copy
SQUIRREL_MANAGER_RIME_DIR=/tmp/rime-copy go run .
```

## 快捷键

| 快捷键 | 功能 |
|---|---|
| `Cmd + 1..6` | 切换 总览 / 方案与词库 / 输入设置 / 我的词 / 外观与按键 / 备份与同步 |
| `Cmd + ,` | 设置（路径复制、脱敏日志导出、关于） |
| `Cmd + R` | 刷新本地环境检测 |
| `Cmd + D` | 重新部署并验证 |

## 开发与测试

```bash
go test ./...
go vet ./...
```

手动验收清单见 [docs/MANUAL-TEST.md](docs/MANUAL-TEST.md)。更新与回滚类功能先在 `~/Library/Rime` 的副本目录上验证，再碰真实目录。

## 项目结构

```text
squirrel-manager/
├── main.go                 # 入口
├── mygo.json               # MyGo 打包配置
├── resources/icon.png      # 应用图标
├── docs/MANUAL-TEST.md     # 手动验收清单
└── internal/
    ├── app/                # MyGo Native UI 层（六页 + 设置）
    ├── rime/               # Rime 目录检测、补丁写入、部署验证、同步配置
    ├── catalog/            # 雾凇拼音检查更新与安全升级
    ├── snapshot/           # 快照与回滚
    ├── syncbackend/        # 本地目录 / S3 / WebDAV 同步后端与钥匙串
    ├── doctor/             # 健康检查
    ├── platform/           # 平台抽象层（Windows 小狼毫预留）
    └── runner/             # 外部命令执行封装
```

## License

MIT
