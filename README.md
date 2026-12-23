# SonicTag

> 面向本地音乐曲库与 PT 保种场景的音乐元数据刮削与自动整理 Web 服务。

## 核心特性

- **增量曲库扫描与 CUE 整轨支持**
  - 增量扫描源目录音频文件（FLAC / WAV / MP3 / M4A / ALAC / AAC / OGG / OPUS / APE / WV / DSD 等），自动区分 `待刮削`、`待整理`、`已整理` 与 `异常` 状态。
  - 自动识别并解析单文件整轨 CUE（自动检测 UTF-8 / UTF-16 / GB18030 / GBK 编码），整理时通过 `ffmpeg` 无损分轨，不改动原始音频与 CUE 文件。
- **多源聚合刮削**
  - 内置网易云音乐、QQ 音乐、酷狗、酷我、咪咕、MusicBrainz、Discogs、iTunes、Deezer 等多刮削源。
  - 支持自定义源优先级、启用/禁用单个源、同专辑优先复用同源、繁体自动转简体（OpenCC），以及按字段精细控制刮削范围（标题、艺人、专辑、年份、音轨号、流派、封面、歌词）。
  - 支持查看并切换多源候选结果，支持自定义关键词定向重新刮削与手动编辑标签。
- **灵活整理与 PT 保种安全**
  - 支持 **硬链接（Hardlink）**、**复制（Copy，支持 CoW Reflink）**、**移动（Move）** 三种整理方式。
  - **PT 100% 安全硬链接模式**：绝不修改源文件任何字节，元数据自动以 Sidecar 外置文件（`.nfo` / `.lrc` / `cover.jpg`）形式输出。
  - 复制/移动模式支持将标签、封面与歌词直接内嵌写入音频文件，或自由切换为外置 Sidecar 模式。
  - 统一路径命名模板（如 `{albumArtist}/{album} ({year})/{track2} - {title}`），实时预览目标路径；支持重新整理自动清理旧文件与**一键撤销整理**。
- **精细化自动化流水线**
  - 支持独立开关与参数配置的三阶段流水线：**自动检测新曲入库**（实时目录监听 + 定时轮询兜底 + 写入稳定防抖）→ **自动刮削元数据** → **自动整理归档**（支持仅处理本次新曲、最低匹配分门槛、要求含封面/歌词等条件）。
- **现代化 Web 控制台**
  - 可收缩一二级树形侧边栏、深色 / 浅色 / 跟随系统三态主题、非线性过渡动效、全列排序与分页、封面悬浮放大预览、全站操作二次确认（PopConfirm）以及实时 SSE 任务进度与逐曲任务日志。

## 技术栈

- **Monorepo**: `pnpm` Workspace
- **Shared** (`@sonictag/shared`): TypeScript 共享类型、路径模板渲染器、刮削源注册表
- **Server** (`packages/server`): Go（零 CGO）、`net/http`、`modernc.org/sqlite`（纯 Go 内嵌 SQLite）、`go-flac` / `id3v2` / `dhowden/tag`（原生音频标签读写）、`opencc`（纯 Go 繁简转换）
- **Web** (`@sonictag/web`): Vue 3、Pinia、Tailwind CSS v4、Lucide Icons、Vite

## 环境要求

- **Go** >= 1.25（后端服务编译与运行）
- **Node.js** >= 20 & **pnpm** >= 9（前端 Vue 构建）
- **ffmpeg**（可选，仅在使用单文件 CUE 无损分轨或特殊音频封装回退时需要）

## 单文件直接运行（推荐）

前往 [Releases](https://github.com/MyFaith/sonictag/releases/latest) 下载对应系统的压缩包，解压后直接运行即可，无需安装运行环境（macOS / Linux 压缩包已保留可执行权限）：

| 系统 | 下载文件 |
| --- | --- |
| Windows（64 位） | `sonictag-windows-x64.zip` |
| macOS（Apple 芯片） | `sonictag-macos-arm64.tar.gz` |
| macOS（Intel 芯片） | `sonictag-macos-x64.tar.gz` |
| Linux（64 位） | `sonictag-linux-x64.tar.gz` |
| Linux（ARM64） | `sonictag-linux-arm64.tar.gz` |

启动后会自动打开浏览器，并在控制台显示本机和局域网访问地址。

- **自定义端口**：`PORT=3841 ./sonictag-macos-arm64`（或加上 `--port 3841`）
- **不自动打开浏览器**：`AUTO_OPEN=false ./sonictag-macos-arm64`（或加上 `--no-open`）

**macOS 首次运行提示**

由于未做 Apple 开发者公证，浏览器下载并解压后首次运行仍可能被系统拦截。可在终端执行以下命令后启动（Intel 机器请替换为 `sonictag-macos-x64`）：

```bash
xattr -d com.apple.quarantine sonictag-macos-arm64
./sonictag-macos-arm64
```

## Docker 部署

镜像已预装 `ffmpeg`，支持 `linux/amd64` 与 `linux/arm64`，开箱即用。首次访问会引导设置登录密码。

### 方式 1：Docker Compose

```yaml
services:
  sonictag:
    image: ghcr.io/myfaith/sonictag:latest
    container_name: sonictag
    restart: unless-stopped
    ports:
      - "3840:3840"
    environment:
      - TZ=Asia/Shanghai
      - PORT=3840
      - SONICTAG_DB_PATH=/data/sonictag.db
    volumes:
      - ./data:/data
      # 统一挂载媒体父目录，保证源目录与整理目录同分区以支持硬链接保种
      - /path/to/media:/media
```

启动服务：

```bash
docker compose up -d
```

### 方式 2：Docker CLI

```bash
docker run -d \
  --name sonictag \
  --restart unless-stopped \
  -p 3840:3840 \
  -e TZ=Asia/Shanghai \
  -e SONICTAG_DB_PATH=/data/sonictag.db \
  -v $(pwd)/data:/data \
  -v /path/to/media:/media \
  ghcr.io/myfaith/sonictag:latest
```

启动后访问 `http://<服务器IP>:3840` 即可。

### 本地自行构建镜像

```bash
docker build -t sonictag:local .
```

## 快速开始（源码运行）

### 1. 安装依赖

```bash
pnpm install
```

### 2. 开发模式运行

同时启动后端服务（默认 `http://127.0.0.1:3840`）与前端开发服务器（默认 `http://127.0.0.1:5173`）：

```bash
pnpm dev
```

也可分别启动：

```bash
pnpm dev:server
pnpm dev:web
```

### 3. 生产构建与启动

```bash
pnpm build
pnpm start
```

生产模式下，后端服务会自动托管 `packages/web/dist` 静态资源，直接访问 `http://127.0.0.1:3840` 即可。

## 环境变量

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `3840` | 后端 HTTP 服务端口 |
| `HOST` | `0.0.0.0` | 后端监听地址 |
| `AUTO_OPEN` | `true` | 启动后自动打开浏览器（Docker / 无图形环境自动跳过） |
| `SONICTAG_DB_PATH` | `./data/sonictag.db` | SQLite 数据库文件路径（Docker 默认 `/data/sonictag.db`） |

## 目录结构

```text
sonictag/
├── packages/
│   ├── shared/          # 共享类型定义、刮削源配置与路径模板引擎
│   ├── server/          # Go API、SQLite 持久化、扫描/刮削/整理/自动化引擎
│   └── web/             # Vue 3 + Tailwind CSS v4 前端控制台
├── package.json
├── pnpm-workspace.yaml
└── tsconfig.base.json
```

## 测试与类型检查

```bash
# 全量类型检查
pnpm typecheck

# 全量构建
pnpm build

# 运行单元测试
pnpm test
```
