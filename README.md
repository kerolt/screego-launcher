# Screego Launcher

[Screego](https://github.com/screego/server) 的桌面启动器，面向**局域网**场景：HTTP 直连、无需证书，自带 screego 内核。

技术栈：Wails v3（Go）+ React 18 + TypeScript + Vite。内置内核在构建时嵌入 Go 二进制，应用本体是单个可执行文件。

## 功能

- 一键启动 / 停止 `screego serve`
- 图形化选择网卡，自动写入 `SCREEGO_EXTERNAL_IP`
- 应用内查看 / 编辑 / 保存 `screego.config`（Go 侧校验：`SCREEGO_SECRET` 脱敏回显、仅允许 `SCREEGO_*` 键、保留注释）；也可一键用系统默认编辑器打开
- 启动后展示局域网访问链接（复制 / 浏览器打开）
- 内置 screego 内核；启动时自动检查 GitHub Releases，可一键更新 / 切换 / 回滚内核
- 应用自身也基于 GitHub Releases 自更新：检测到新版本时标题栏出现“↑ 更新”胶囊按钮，点一下下载、替换 `.app` 并自动重启
- 标题栏右上角“关于”弹窗：应用简介、应用版本 / 内核版本、检查更新与仓库链接
- 实时显示 screego 运行日志
- 关闭窗口不退出：Dock 驻留、服务保持运行；Cmd+Q / 菜单 Quit 才会停止内核并退出

## 开发

依赖：Go 1.26+、Node 22+、Wails3 CLI v3.1.0、GNU Make、Xcode Command Line Tools（仅 macOS 构建需要）。

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
make pack-core   # 下载当前平台的 screego 内核到 assets/cores/
make dev         # Wails dev：Vite HMR + Go 热重建
```

`make dev` 内部由 `wails3 dev` 驱动 Make 目标：`make dev-build` 生成 bindings、构建前端并编译 Go 开发二进制；`make dev-frontend` 启动 Vite；`make dev-run` 生成 `.dev.app` 并运行。项目不使用 Wails Taskfile，所有流程由 `Makefile` 编排。

Windows 上运行 Make 需要提供 `sh`（Git Bash / MSYS2）。

## 构建与打包

```bash
make pack-core      # 将 screego 内核嵌入构建产物

# macOS（需在 macOS 上执行）
make build-macos    # bin/Screego Launcher
make package-macos  # bin/Screego Launcher.app + bin/Screego Launcher.dmg

# Windows（可在 macOS 上交叉编译）
make build-windows   # bin/Screego Launcher.exe
make package-windows # exe + bin/Screego Launcher-windows-amd64.zip

# 当前宿主平台
make build
make package
```

macOS 产物为 ad-hoc 签名、未公证；首次打开需在“系统设置 → 隐私与安全性”中允许。启动器会自动去除内核的 quarantine 属性（`xattr -dr`），因此内核无需手动处理。

其他常用目标：`make deps`、`make bindings`、`make icons`、`make typecheck`、`make test`、`make clean`、`make distclean`。

## 目录结构

```
main.go               Wails 入口：应用/窗口/单实例/退出生命周期
core/                 Go 业务逻辑（package core）
  launcher_service.go 绑定给前端的 Go 服务（GetState、StartServer、CoreUpdate…）与事件推送
  core_manager.go     内核下载、解压、版本校验、切换、回滚
  app_update.go       启动器自身更新：检查 release、下载并用后台脚本替换 .app 后重启
  server_manager.go   screego serve 子进程、端口等待、日志环形缓冲
  screego_config.go   screego.config 模板、校验、SECRET 脱敏、EXTERNAL_IP 改写
  settings.go         launcher.json 读写
  paths.go            运行时目录（~/Library/Application Support/Screego Launcher）、内置内核 FS
  platform.go         screego release asset 名称映射
  models.go           与前端共享的数据结构
  events.go           事件名常量
frontend/             React 18 界面
  src/                App + hooks + components + launcher.ts（bindings 适配层）
  src/types.ts        前端类型定义
  bindings/           wails3 generate bindings 生成（已提交）
build/                Wails 资源：macOS Info.plist/图标/DMG 背景，Windows 图标/清单/版本信息
scripts/pack-core.mjs 内核打包脚本
assets/cores/         内置内核（pack-core 生成，构建时嵌入 Go 二进制）
Makefile              项目流程编排（dev / build / package / bindings / icons…）
```

运行时数据（`~/Library/Application Support/Screego Launcher/`）：

- `cores/` 已安装内核 + `current.json` 指向当前内核
- `config/screego.config` screego 配置
- `config/launcher.json` 启动器设置
- `logs/` 预留日志目录

启动 screego 时，启动器会把 `config/screego.config` 复制到当前内核目录旁边（screego 只自动加载可执行文件旁的配置），并以该目录为 cwd 运行。

## 说明

- 仅支持局域网 HTTP 模式；公网使用请自行配置 TLS 或反向代理（编辑 `screego.config` 即可，启动器不会覆盖除 `SCREEGO_EXTERNAL_IP` 外的设置）。
- 内核更新流程：下载 → 解压 → 版本校验 → 原子切换 `current.json` → 清理旧内核；任一步失败自动回滚到之前的内核。更新期间若服务在运行，会在新内核上重启服务。
- 应用自更新流程（macOS）：检查 release → 下载 `Screego Launcher.zip` → `ditto` 解压并校验版本 → 退出进程 → 后台脚本把旧 bundle 移到 `.old-update`、换入新 bundle 并 `open`；任一步失败恢复旧 bundle 并重新打开。其他平台或无法写入应用目录时会提示前往 GitHub Releases 手动下载。
- 只有检测到新版本时标题栏才出现“更新”胶囊；版本号在构建时通过 `-X main.version=$(APP_VERSION)` 注入（CI 用 tag，本地 `git describe`）。
- 运行中切换内核会先停止服务、等待端口释放，再在新内核上重启。
