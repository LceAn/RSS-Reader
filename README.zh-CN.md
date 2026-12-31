# RSS Reader

> 轻量、自托管的 RSS 聚合与关键词通知服务。

[![CI](https://github.com/LceAn/RSS-Reader/actions/workflows/ci.yml/badge.svg)](https://github.com/LceAn/RSS-Reader/actions/workflows/ci.yml)
[![Go 1.27.5+](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8.svg?logo=go&logoColor=white)](go.mod)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED.svg?logo=docker&logoColor=white)](Dockerfile)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[English](README.md) · 简体中文

RSS Reader 定时聚合多个 RSS、Atom 或 JSON Feed，在文章标题命中监听关键词后，通过 Telegram、飞书或钉钉发送通知。服务同时提供简洁的响应式阅读页面，实时展示内容与抓取状态，并允许单个管理员在浏览器里修改订阅源、关键词、刷新参数和通知渠道。服务以单个 Go 二进制或一个非 root 的多架构 Docker 镜像运行。

## 功能特性

- **并发抓取**：多个订阅源并发抓取（最多 8 个），同一时刻只运行一轮刷新任务。单个订阅源连续失败 3 次后自动退避（刷新周期乘以连续失败次数，封顶 60 分钟），抓取成功一次即恢复。
- **全局和单源关键词匹配**：文章标题与关键词列表做不区分大小写的匹配；配置加载时忽略空值并合并重复项。
- **三种通知渠道**：Telegram、飞书和钉钉，可同时启用多个。仅在至少一个渠道投递成功后才会把链接写入归档，失败的投递会在后续轮次重试。
- **无需构建的实时界面**：Vue 3 + WebSocket 界面内嵌在二进制中；不需要 Node.js、打包器或外部 CDN。
- **网页管理**：可选启用的单管理员登录，可在设置抽屉里修改订阅源、关键词、刷新周期、推送周期、列表高度和通知渠道；监听地址、端口和归档路径保持只读。
- **安全的配置热重载**：`config.json` 校验后无需重启即可生效；新的无效配置不会替换当前运行的配置。管理接口保存配置时使用 `ETag` / `If-Match` 版本校验和临时文件原子替换。
- **密钥不进入浏览器**：配置接口会隐藏 Token、Webhook、Chat ID 和订阅地址路径；`GET /api/config` 只返回订阅域名和渠道状态。所有密钥都可以通过环境变量注入。
- **日常运维能力**：OPML 2.0 导入/导出、推送历史（内存保留最近 200 条，并落盘为 JSONL）、抓取与通知共用的出站代理、健康检查与就绪检查、优雅退出，以及面向 linux/amd64 和 linux/arm64 的非 root Docker 镜像。

## 快速开始

### 本地运行

需要 Go 1.27.5 或更高版本。

```bash
git clone https://github.com/LceAn/RSS-Reader.git
cd RSS-Reader
cp config.example.json config.json
go run .
```

PowerShell：

```powershell
git clone https://github.com/LceAn/RSS-Reader.git
Set-Location RSS-Reader
Copy-Item config.example.json config.json
go run .
```

启动后访问 [http://127.0.0.1:8080](http://127.0.0.1:8080)。先在 `config.json` 的 `values` 中加入订阅地址；修改订阅源、关键词、刷新周期或通知设置后，服务会自动重载。

如需在网页中编辑设置，请在启动前配置至少 12 位的管理员密码：

```bash
export RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password'
go run .
```

PowerShell：

```powershell
$env:RSS_READER_ADMIN_PASSWORD = 'replace-with-a-strong-password'
go run .
```

未配置管理员密码时，设置抽屉保持只读。

### Docker：直接使用已发布镜像（推荐）

多架构镜像（linux/amd64、linux/arm64）仅在同一 `main` 提交或 `v*` 标签通过 CI 后发布到 GHCR；手动发布可在对应 ref 上运行 CI 工作流，发布前会重新检查：

```bash
docker run -d --name rss-reader \
  -p 8080:8080 \
  -e RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password' \
  -v rss-reader-data:/app/data \
  ghcr.io/lcean/rss-reader:latest
```

容器首次启动会以内置示例配置为种子生成 `/app/data/config.json`。打开 `http://127.0.0.1:8080`，登录管理页即可添加订阅、关键词、通知渠道和出站代理，全部改动保存在 `rss-reader-data` 卷中，重启不丢。

- 镜像标签：`latest`（默认分支最新）、`main`（同 latest）、`vX.Y.Z`（发布 tag）。
- 容器内需要代理出站时，在网页管理页配置 `proxy`（如 `http://host.docker.internal:7890`），或启动时加 `-e RSS_READER_PROXY=...`。

### Docker：从源码构建（Compose）

```bash
cp config.example.json config.json
export RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password'
docker compose up -d
```

Compose 配置在本地已有已发布镜像时优先使用镜像，否则从本地 Dockerfile 构建；需要强制本地重建时运行 `docker compose build --no-cache`。服务只映射到宿主机的 `127.0.0.1:8080`，容器以非 root 用户运行。本地 `config.json` 只是配置种子，仅在配置文件尚不存在时复制一次；网页保存后的配置和归档数据都保存在 `rss-reader-data` 卷中。国内网络构建可加代理参数：`docker compose build --build-arg GOPROXY=https://goproxy.cn,direct`。

```bash
docker compose logs -f
docker compose down
```

## 使用

### 网页管理边界

| 设置项 | 网页中的行为 |
| --- | --- |
| 订阅源、监听关键词 | 登录后可增删改（各最多 200 个；订阅地址最长 2048 字符，关键词最长 128 字符）。 |
| 抓取周期、前端推送周期、列表高度 | 登录后可修改并即时热重载（抓取周期 1–10080 分钟，推送周期 0–10080 分钟，列表高度 240–1600 px）。 |
| 监听地址、端口、归档路径 | 只读；地址和端口修改后需要重启服务。 |
| 通知渠道 | 登录后可启停，并可写入新的渠道凭据。 |
| Token、Webhook、Chat ID、签名密钥 | 只写不读：页面仅显示是否已配置，留空会保留原值。 |
| 环境变量管理的通知字段 | 只读；网页不能覆盖对应环境变量。 |

通知凭据不会由 `GET /api/admin/config` 返回，也不会在保存响应中回显。关闭渠道会清除该渠道在 `config.json` 中的配置；由环境变量完整启用的渠道需要在部署环境中关闭。网页保存采用配置版本校验和临时文件原子替换：若配置已被其他操作更新，旧页面不会直接覆盖新内容；新配置校验失败时，服务继续使用上一份有效配置。

### OPML 导入与导出

登录管理后，设置抽屉的「订阅源」区提供 OPML 导入/导出按钮。两者调用同一套管理接口，命令行也可直接使用，便于在多个 RSS 服务之间迁移订阅：

- **导出**：`GET /api/admin/opml`（需管理员会话），返回当前全部订阅的 OPML 2.0 文件；标题优先使用已抓取的 Feed 标题。
- **导入**：`POST /api/admin/opml`，需登录会话、CSRF 令牌与 `If-Match` 配置版本（与配置编辑同一套并发保护）。解析所有带 `xmlUrl` 的 outline（含分组嵌套），自动去重并跳过非 http(s) 链接，遵守 200 个订阅的上限；成功后立即触发一次刷新。网页导入会在有未保存的编辑修改时暂停，避免覆盖草稿。

```bash
curl -b cookies.txt -H "X-CSRF-Token: $CSRF" -H "If-Match: $ETAG" \
  --data-binary @subscriptions.opml http://127.0.0.1:8080/api/admin/opml
```

### 单源规则和抓取情况

登录后打开 **设置 → 编辑 → 订阅源**。每个源可以选 **跟随全局**、**自定义关键词** 或 **静音**。自定义关键词每行一个，会替代本源的全局规则。静音只关闭通知，仍正常抓取。例如下面的配置片段让第一个源只关注发布和更新，第二个源只读。

```json
{
  "values": ["https://example.org/news.xml", "https://example.org/reading.xml"],
  "keywords": ["每周"],
  "feedKeywords": {
    "https://example.org/news.xml": ["发布", "更新"],
    "https://example.org/reading.xml": []
  }
}
```

编辑页加载时展示最近抓取时间、耗时、成功率、缓存复用次数和退避时间。统计在重启后重新开始，跳过的轮次不计入分母。收到有效的 HTTP 304 算成功。RSS、Atom 和 JSON 原文解压后上限为 32 MiB。缓存校验信息只保存在内存中。即使置顶文章不变，后面的新文章和标题变动也会正常更新。

每轮抓取都会用当前规则检查缓存中的文章。此前投递失败的链接可以重试，已归档的链接会跳过。首次开启渠道或修改关键词可能命中当前列表中的旧文章。OPML 只交换订阅地址。

### 推送历史

每次关键词命中并尝试投递通知时（无论成败）都会记录一条：时间、来源、标题、链接、成功与否与失败摘要。设置抽屉登录后可见「推送历史」区块。记录以 JSONL 追加保存在归档文件同目录的 `notifications.jsonl`，重启后自动恢复，内存中保留最近 200 条。记录不包含任何通知密钥。

### HTTP 接口

| 接口 | 说明 |
| --- | --- |
| `GET /` | RSS 阅读页面 |
| `GET /feeds` | 当前内存中的 Feed 数据 |
| `GET /ws` | WebSocket 状态与内容推送 |
| `GET /api/config` | 脱敏配置，仅展示订阅域名和通知渠道状态 |
| `GET /api/auth/session` | 管理登录状态；已登录时返回 CSRF 令牌 |
| `POST /api/auth/login` | 建立单管理员会话 |
| `POST /api/auth/logout` | 注销管理会话 |
| `GET /api/admin/config` | 登录后读取可编辑配置及其 `ETag` |
| `PUT /api/admin/config` | 登录后保存可编辑配置（需 `X-CSRF-Token` 与 `If-Match`） |
| `GET /api/admin/opml` | 登录后导出 OPML 2.0 订阅列表 |
| `POST /api/admin/opml` | 登录后从 OPML 导入订阅（需 `X-CSRF-Token` 与 `If-Match`） |
| `GET /api/admin/history` | 登录后读取最近推送历史（`?limit=` 默认 50、上限 200，新到旧） |
| `GET /healthz` | 进程存活检查 |
| `GET /readyz` | 首轮抓取完成后的就绪检查 |
| `GET /static/` | 内嵌静态资源（Vue 界面），支持 `ETag` 协商缓存 |

管理接口可修改订阅源、关键词、抓取周期、前端推送周期、列表高度、出站代理和通知渠道。通知凭据是只写字段；环境变量管理的字段不能由网页覆盖。监听地址、端口和归档路径保持只读。

## 配置

完整模板见 [`config.example.json`](config.example.json)。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `host` | string | HTTP 监听地址；留空时使用 `127.0.0.1` |
| `port` | number | HTTP 监听端口，范围 `1`–`65535` |
| `values` | string[] | RSS、Atom 或 JSON Feed 地址 |
| `refresh` | number | 后端抓取周期，单位为分钟，必须大于 `0` |
| `autoUpdatePush` | number | 页面内容检查周期，单位为分钟；`0` 表示关闭后续推送 |
| `listHeight` | number | 阅读页中每个订阅列表的高度，范围 `240`–`1600` px；窄屏自动限制为视口高度的 62% |
| `proxy` | string | 抓取与通知的出站代理（`http://`、`https://`、`socks5://`、`socks5h://`），留空直连；支持热重载，可在管理页修改；`localhost` / `127.0.0.1` 始终直连 |
| `feedKeywords` | object | 可选，以完整订阅地址为键。缺省继承全局，`[]` 表示静音，非空数组替代本源全局匹配规则。 |
| `keywords` | string[] | 文章标题监听关键词，命中任意一个即进入通知流程 |
| `notify` | object | Telegram、飞书和钉钉通知配置 |
| `archives` | string | 已成功通知链接的本地归档路径 |
| `webTitle` / `webDes` | string | 浏览器标签页标题与页面描述 |
| `github_*` | string | 已废弃：页面不再展示页脚链接，字段仅为兼容旧配置保留 |

`host` 和 `port` 的修改需要重启服务，其余常用字段支持热重载。保存的新配置必须通过完整校验，否则不会替换当前运行配置。

### 环境变量

环境变量优先于 JSON 配置，建议用它们提供所有敏感值。

| 环境变量 | 用途 |
| --- | --- |
| `RSS_READER_CONFIG` | 配置文件路径，默认 `config.json` |
| `RSS_READER_HOST` | 覆盖 `host` |
| `RSS_READER_PORT` | 覆盖 `port` |
| `RSS_READER_PROXY` | 覆盖出站代理；设置后管理页的代理字段变为只读 |
| `RSS_READER_ARCHIVES` | 覆盖归档文件路径 |
| `RSS_READER_FEISHU_API` | 飞书 Webhook |
| `RSS_READER_TELEGRAM_API` | Telegram API 模板 |
| `RSS_READER_TELEGRAM_TOKEN` | Telegram Bot Token |
| `RSS_READER_TELEGRAM_CHAT_ID` | Telegram Chat ID |
| `RSS_READER_DINGTALK_WEBHOOK` | 钉钉 Webhook |
| `RSS_READER_DINGTALK_SIGN` | 钉钉签名密钥 |
| `RSS_READER_ADMIN_PASSWORD` | 网页管理密码，至少 12 位；留空时禁用编辑 |
| `RSS_READER_ADMIN_PASSWORD_FILE` | 从文件读取网页管理密码，适合容器 Secret |
| `RSS_READER_CONFIG_SEED` | 配置文件尚不存在时复制的种子配置（由 `docker-entrypoint.sh` 使用，默认 `/app/config.example.json`） |

PowerShell 示例：

```powershell
$env:RSS_READER_TELEGRAM_TOKEN = "YOUR_BOT_TOKEN"
$env:RSS_READER_TELEGRAM_CHAT_ID = "YOUR_CHAT_ID"
go run .
```

### Telegram 示例

```json
{
  "api": "https://api.telegram.org/bot${token}/sendMessage",
  "chat_id": "YOUR_CHAT_ID",
  "token": "YOUR_BOT_TOKEN"
}
```

发送时会把 `${token}` 替换为实际 Bot Token。

## 安全建议

`config.json` 和 `archives.txt` 是本地运行数据，不应提交到 Git。仓库已忽略这两个文件，并提供不含真实凭据的 `config.example.json`。

如果旧提交中曾包含 Token、Webhook、Chat ID 或带认证参数的订阅地址，仅添加 `.gitignore` 无法清除 Git 历史。请先轮换凭据，再根据需要清理历史记录。

服务默认只监听回环地址。需要远程访问时，通知凭据会通过管理请求写入服务，因此必须使用带 TLS 和身份验证的反向代理，不要直接监听公网网卡。

管理会话保存在内存中，使用 `HttpOnly`、`SameSite=Strict` Cookie，并要求同源请求和 CSRF 令牌。同一来源连续 5 次登录失败会被封禁 5 分钟。管理员密码不会写入 `config.json`，也不要把它放进仓库中的 Compose 文件或 `.env` 示例。

## 项目结构

```text
main.go                 HTTP 服务、模板、WebSocket 与退出流程
admin.go                单管理员认证、内存会话、CSRF、登录限速
admin_config.go         可编辑配置接口：ETag 校验、字段校验与脱敏
admin_opml.go           OPML 2.0 导入/导出
admin_history.go        推送历史接口
globals/                线程安全运行时状态、退避、推送历史与嵌入式静态资源
models/                 配置与 Feed 数据模型
utils/feed.go           抓取调度、热重载、匹配和通知流程
utils/notify.go         通知渠道与 HTTP 投递
globals/static/         Vue 3 阅读界面
config.example.json     安全配置模板
docker-entrypoint.sh    容器首次启动时生成配置种子
Dockerfile              非 root 容器镜像
compose.yaml            本地容器编排
.github/workflows/      CI（测试、vet、govulncheck、构建、Docker 构建）与 GHCR 发布
```

## 开发与测试

```bash
go test ./...
go vet ./...
go test -race ./...
go build ./...
```

`-race` 需要本机启用 CGO，并安装可用的 C 编译器。GitHub Actions（`.github/workflows/ci.yml`）会执行单元测试（含竞态检测）、`go vet`、`govulncheck`、`go build` 和 Docker 构建。

## 文档

- [CHANGELOG.md](CHANGELOG.md)：重要变更记录，格式参考 Keep a Changelog。
- [ROADMAP.md](ROADMAP.md)：未来更新计划。
- [README/function.md](README/function.md)：运行机制说明。
- [README/update.md](README/update.md)：详细更新记录。

## 致谢

本项目基于原作者的 RSS-Reader 开源项目二次优化，逐步加入了多渠道通知、配置热重载与脱敏配置接口等改进（详见 [CHANGELOG.md](CHANGELOG.md)）。

## 许可证

MIT — 见 [LICENSE](LICENSE)。
