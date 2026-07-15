# Wallpaper Unpack

一个使用 Go、React 和 shadcn/ui 构建的 Wallpaper Engine `scene.pkg` 在线解包工具。前端被嵌入 Go 可执行文件，服务默认监听 `:3178`。

## 本地运行

```powershell
cd web
npm install
npm run build
cd ..
go run .
```

打开 <http://127.0.0.1:3178>。

前端开发时可分别运行 `go run .` 和 `cd web && npm run dev`，Vite 会把 `/api` 代理到 3178。

## 构建

Windows PowerShell：

```powershell
.\scripts\build.ps1
```

Linux/macOS：

```sh
sh ./scripts/build.sh
```

产物输出到 `bin/`，包含 Windows/Linux 的 amd64 与 arm64 版本。

## Docker

```sh
docker compose up --build -d
```

公网部署应在应用前配置 HTTPS 反向代理。`Caddyfile.example` 提供了请求体大小和长时间上传配置示例。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `:3178` | HTTP 监听地址 |
| `DATA_DIR` | `./data` | 上传及 ZIP 临时目录 |
| `MAX_UPLOAD_BYTES` | `2147483648` | 单个上传文件上限 |
| `MAX_EXTRACTED_BYTES` | `8589934592` | PKG 条目逻辑总大小上限 |
| `MAX_ENTRIES` | `100000` | PKG 条目数量上限 |
| `WORKERS` | `2` | 并行处理任务数 |
| `QUEUE_SIZE` | `20` | 等待队列长度 |
| `JOB_TTL` | `1h` | 完成或失败后的保留时间 |
| `TRUST_PROXY` | `false` | 是否信任 `X-Forwarded-For`；仅在可信反代后启用 |

匿名服务默认限制每个 IP 同时一个任务、每小时三个任务。TEX 的 RGBA8888、R8、RG88、DXT1/3/5（含 LZ4）会转换为 PNG，动画纹理转换为 GIF，内嵌图片或 MP4 会解封装为对应扩展名。无法识别的 TEX 会保留原文件，并在 ZIP 中加入 `TEX_CONVERSION_WARNINGS.txt`。

## 验证

```sh
go test -race ./...
cd web
npm run lint
npm run build
```

格式参考和许可信息见 `THIRD_PARTY_NOTICES.md`。
