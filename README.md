# 视频库

访客打开首页即可搜索和观看视频。点击视频卡片会在新标签页打开播放页，播放器下方可以浏览、放大视频截图，或从某张截图对应的时间点开始播放。管理员登录后可以上传、编辑标题和简介、删除视频，以及操作系统设置。

## 在 Windows 本地运行

安装 Go、Node.js 和 pnpm，并将 FFmpeg 和 FFprobe 加入 PATH。在 PowerShell 中启动开发环境：

```powershell
.\dev.bat
```

打开 `http://127.0.0.1:5173`，点击右上角的「管理员登录」。如果还没有管理员，填写账号、密码和确认密码后，点击「创建并登录」。管理员账号保存在 SQLite 的 `users` 表。已有账号时，直接用原账号登录。

首次设置请在运行视频库的电脑上通过本机地址完成。直接运行已嵌入前端的 Go 服务时，默认地址是 `http://127.0.0.1:34115/admin/login`。设置完成后可以按部署配置通过网络访问，前端和 `/api` 应使用同一个站点。管理员会话有效期为 24 小时，服务重启后需要重新登录。

| 环境变量 | 用途 |
| --- | --- |
| `VIDEO_HUB_MEDIA_DIR` | 可选，媒体目录，默认为数据库所在目录的 `video-hub-media` 子目录。 |
| `VIDEO_HUB_FFMPEG`、`VIDEO_HUB_FFPROBE` | 可选，可执行文件的完整路径。默认从 PATH 查找。 |
| `VIDEO_HUB_SECURE_COOKIE` | 通过 HTTPS 反向代理部署时设为 `1`。 |

每次可上传一个最高 4 GiB 的视频，支持常见的 MP4、MOV、MKV、WebM、AVI 等容器。上传表单默认直接使用原文件播放，播放能力取决于浏览器对源格式和编码的支持。勾选「转码为 H.264 MP4」会另外生成兼容性更好的播放文件。

上传时可选「固定间隔」或「智能截图」。固定间隔默认每 60 秒一张；智能截图提取原视频编码中的关键帧，使用实际时间点跳播。两种模式都生成封面，并可搭配任一种播放方式。备份时同时保留 SQLite 文件和媒体目录。站点部署到网络后，该网络上的访客可以直接观看已处理完成的视频。

## 视频剪辑

管理员可以从「视频管理」中选择「剪辑」，或在「视频剪辑」中创建空白项目。上传素材或从视频库添加视频后，点击素材旁的「视频」或「音频」将其加入轨道。选择片段后拖动两端裁剪，拖动片段调整顺序或音频起点。将播放指针移至片段内部即可分割。

项目会自动保存。导出使用当前项目版本，生成 1080p、30 帧的 H.264/AAC MP4。画布方向跟随第一段视频，音频会在视频结束时截断。导出完成后可下载或保存到视频库。项目中的素材和成片位于媒体目录下的 `edit-<项目 ID>` 文件夹。

## 项目骨架

Go Quick is a small starter for applications that share one Go HTTP API and React frontend across two runtimes:

- A Wails desktop application starts the Go server on an available loopback port and opens its embedded frontend.
- A browser deployment runs the same Go HTTP server and serves the built frontend, or hosts the frontend separately and proxies `/api` to Go.

The standalone web server is the primary runtime for the video library.

## Development

Requirements: Go, Node.js, pnpm, and the platform prerequisites for Wails when building desktop binaries.

Run `dev.bat` on Windows. It starts the Go API at `127.0.0.1:34115` and Vite at `127.0.0.1:5173`. Vite proxies `/api` to the Go server. To change the API port, set the matching target in Vite's `GO_QUICK_API_URL` environment variable and the Go process's `GO_QUICK_ADDR` variable.

Run the API and embedded web server directly with:

```sh
go run ./cmd/server
```

The server listens on `127.0.0.1:34115` by default. Set `GO_QUICK_ADDR` to change the address; for example, use `0.0.0.0:8080` when the server must accept connections from other machines. Set `GO_QUICK_DB` to choose the SQLite file path; by default it uses the operating system's user config directory under `go-quick/go-quick.db`. Build the frontend first if you want the server to serve the real UI rather than the checked-in placeholder page.

## Build

On Windows, run:

```powershell
./build.ps1
```

The script builds the frontend, copies it into the Go embed directory, then creates `dist/go-quick.exe` (Wails desktop) and `dist/go-quick-server.exe` (HTTP server with embedded frontend).

On Linux, install Go, Node.js, and pnpm. The Wails desktop build also requires a C compiler, `pkg-config`, and the GTK 4, WebKitGTK 6.0, and libsoup 3 development packages. On Ubuntu 24.04 LTS, install the system dependencies with the following commands.

```sh
sudo apt update
sudo apt install build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev libsoup-3.0-dev
```

Run `./build.sh` from the repository root. The script installs frontend dependencies using the lockfile and produces `dist/go-quick` (desktop) and `dist/go-quick-server` (HTTP server).

If the desktop app exits on Ubuntu GNOME with a GSettings error about `org.gnome.settings-daemon.plugins.xsettings` and `antialiasing`, launch it from a terminal inside the GNOME session and try reading the desktop settings through the portal.

```sh
env -u GSETTINGS_SCHEMA_DIR GTK_USE_PORTAL=1 ./dist/go-quick
```

You can check that the session exposes the font setting through the portal with this command.

```sh
busctl --user call org.freedesktop.portal.Desktop /org/freedesktop/portal/desktop org.freedesktop.portal.Settings Read ss org.gnome.desktop.interface font-antialiasing
```

If the schema error persists and XWayland is available, try the X11 backend for this launch with `GDK_BACKEND=x11 ./dist/go-quick`.

## HTTP API

Public video routes are under `/api/videos`. Video management, editing projects, and settings use `/api/admin/videos`, `/api/admin/projects`, and `/api/settings` with an administrator session. GORM migrates the database at startup.

The frontend uses same-origin `/api` requests by default. Set `VITE_API_BASE_URL` at frontend build time when the API is hosted on a separate origin, and configure `GO_QUICK_CORS_ORIGINS` on the Go server as a comma-separated allowlist of frontend origins. In a same-origin B/S deployment, route `/api` to Go with the web server or reverse proxy; CORS is not needed in that setup.

## Layout

```text
cmd/
  desktop/       Wails entry point; starts Go on an ephemeral loopback port
  server/        Standalone HTTP entry point
internal/
  api/           HTTP routes and CORS configuration
  appserver/     Listener lifecycle and API + frontend wiring
  database/      SQLite connection and GORM auto-migration
  media/         Persistent video queue and FFmpeg processing
  model/         Video and settings persistence models
  webui/         Embedded frontend and SPA fallback
web/             React + TypeScript + Vite video library and admin pages
```
