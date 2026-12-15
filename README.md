# To Do · 待办清单

一个对标 Microsoft To Do 的离线优先待办应用：浏览器端可独立使用，登录后通过 Go 同步服务在多设备之间增量同步。

当前版本：**0.1.0**（见 [VERSION](VERSION) 与 [CHANGELOG.md](CHANGELOG.md)）

## 简介

本仓库包含一个可直接部署的 Web 应用（PWA）、一个轻量同步服务、完整的管理后台，以及 Android / iOS 两个原生客户端：

- 前端：React 18 + TypeScript + Vite，数据落在 `localStorage`，无网络时功能完整可用。
- 服务端：Go `net/http` + SQLite（纯 Go 驱动，无需 CGO），提供注册、登录、账户生命周期、会话管理、管理后台与增量同步接口。
- 同步模型：按用户维护单调递增的 `seq` 游标，客户端推送变更并拉取增量；删除使用墓碑，冲突按最后写入胜出（LWW），批次以 `batchId` 幂等。
- 部署形态：前端产物可内嵌进 Go 二进制，单文件 + SQLite 即可运行；首次启动通过网页引导创建管理员。
- 原生端：Android 用 Kotlin + Jetpack Compose，iOS 用 SwiftUI，均复用同一份契约与离线优先策略，详见 [clients/README.md](clients/README.md)。

项目默认中文界面，面向桌面与移动浏览器。

## 三端

| 端 | 技术栈 | 位置 | 状态 |
| --- | --- | --- | --- |
| Web | React 18 + TypeScript + Vite（PWA） | `src/`、`public/` | 已构建、53 项测试通过；含初始化向导、管理后台与邮箱验证 |
| Android | Kotlin 2.0 + Jetpack Compose + OkHttp + WorkManager | `clients/android/` | `assembleDebug` 成功；JVM 单测 5/5；Compose UI 测试已编译未运行 |
| iOS | SwiftUI + URLSession + XCTest | `clients/ios/` | 源码与 Xcode 工程齐备；本环境无 Xcode，**未编译**（仅语法级自检） |

三端共用同一套 API 契约：`/api/auth/register`、`/api/auth/login`、`/api/sync`，包含 `seq` 游标、墓碑、LWW、`batchId` 幂等与孤儿任务保护。
完整字段、错误码与客户端合并规则见 [clients/README.md](clients/README.md)。

- Android 默认连接 `http://10.0.2.2:8080`（模拟器访问宿主机），可用 `-Ptodo.apiBaseUrl=...` 覆盖。
- iOS 默认连接 `http://127.0.0.1:8080`，可在 `clients/ios/Config/Info.plist` 的 `TodoAPIBaseURL` 修改。
- 两端均支持不登录离线使用，登录后把本地待同步队列增量上传。

## 从零到可用

### 方式一：单二进制（推荐）

需要 Node.js 20+ 与 Go 1.25+：

```bash
npm ci
npm start
```

`npm start` 会依次：构建前端 → 把 `dist` 内嵌进 Go 二进制 → 用 SQLite 启动服务。
打开 `http://localhost:8080`，首次访问会进入**初始化管理员**向导（站点名称、管理员邮箱、密码）；创建完成后自动登录并进入待办。

- 数据库默认在 `./data/todo.db`，可用 `DB_PATH`、`PORT` 覆盖。
- 管理员登录后，侧栏与同步面板会出现「管理后台」入口（`/admin`）。
- 只重建不启动：`npm run build:binary`，产物为 `bin/todo-sync`。
- 也可以直接运行二进制：`PORT=8080 DB_PATH=/var/lib/todo/todo.db ./bin/todo-sync`。

### 方式二：Docker Compose

```bash
docker compose up -d --build
```

访问 `http://localhost:8080`，数据保存在 `todo-data` 卷。可选环境变量：

| 变量 | 说明 |
| --- | --- |
| `TODO_ADMIN_EMAIL` / `TODO_ADMIN_PASSWORD` | 首次启动自动创建管理员，跳过网页向导 |
| `TODO_SITE_NAME` | 站点名称 |

```bash
TODO_ADMIN_EMAIL=admin@example.com TODO_ADMIN_PASSWORD='change-me-123' docker compose up -d --build
```

### 方式三：开发模式

```bash
npm ci
npm run dev          # Vite，/api 代理到 127.0.0.1:8080
```

另开终端：

```bash
cd server
go run .             # 读取 ../dist 作为静态目录
```

开发模式下静态资源来自磁盘（不内嵌），修改前端可热更新。

### 部署提示

- 前后端分域部署时，服务端需要配置 `CORS_ALLOWED_ORIGINS=https://your-frontend.example.com`，否则浏览器预检会 403。
- 邮箱验证默认由 `LogEmailSender` 把链接写入服务端日志；接入真实邮件服务时实现 `EmailSender` 接口并替换 `newHandlerWith` 的构造参数。
- 验证链接域名由 `PUBLIC_BASE_URL` 决定，反向代理场景请设置为外部可访问地址。

### 首次启动与账号

1. 打开首页 → 初始化管理员（或使用上面的环境变量）。
2. 管理员可在「管理后台 → 系统设置」关闭自助注册、调整会话有效期。
3. 普通用户自行注册（若未关闭注册），或由管理员在后台创建/停用/删除。
4. 忘记密码：登录页「忘记密码？」提交申请 → 管理员在后台「重置申请」发放临时密码。

## 特性

### 清单

- 新建、重命名、删除清单，颜色按固定色板轮换。
- 侧边栏显示每个清单的未完成任务数。
- 删除清单需二次确认，会级联删除清单内任务（并生成对应墓碑）。

### 任务

- 输入框回车快速添加任务；点击圆圈完成/取消完成。
- 星标标记「重要」；可设置截止日期、加入「我的一天」。
- 删除任务后 5 秒内可撤销。

### 智能清单

- **我的一天**：手动加入当天任务；跨天后自动清理过期的「我的一天」标记。
- **重要**：聚合所有星标未完成任务。
- **计划内**：按截止日期分为「更早 / 今天 / 明天 / 更晚」，过期任务高亮。

### 重复任务

- 支持每天、每个工作日、每周、每月、每年与自定义间隔（天/周/月/年）。
- 完成任务时生成一条已完成实例，原任务推进到下一次日期；月末与闰年按当月最后一天钳制。
- 若设置了提醒，提醒时间会随下次截止日期平移。

### 提醒

- 可为任务设置具体日期时间提醒。
- 页面打开时每 5 秒检查一次，到点显示页面内提醒；授权后同时发送浏览器系统通知。
- 不支持后台推送，关闭页面后不会提醒。

### 离线

- 所有数据先写入 `localStorage`，断网可正常增删改查。游客使用 `microsoft-todo-web:v4`，登录后按账号使用 `microsoft-todo-web:v4:account:<邮箱>`，账号之间、游客与账号之间互不读写对方数据。
- 恢复在线后自动同步；也可在同步面板手动触发。
- 本地未确认的编辑通过 `pending` 修订号保护，不会被远端结果覆盖。

### PWA

- 提供 `manifest.webmanifest`、应用图标与 Service Worker。
- 导航请求走 network-first，静态资源 cache-first，缓存按版本清理。
- 可添加到桌面/主屏，以 standalone 模式启动。

### 同步

- 邮箱注册/登录，Bearer Token 会话（30 天有效）。
- 增量拉取（`seq` 游标）、墓碑删除、LWW 冲突处理、批次幂等。
- 同步状态可见：未登录 / 离线 / 同步中 / 待同步 / 已同步 / 同步失败。

### 导出与导入

- 一键导出 JSON 备份（文件名 `todo-backup-YYYY-MM-DD.json`）。
- 导入前做结构与引用校验，导入后整体替换本地数据并排队上传。

## 账户与权限

### 角色

| 角色 | 说明 |
| --- | --- |
| `admin` | 首个账号（初始化或环境变量创建）为管理员；可进入 `/admin` 管理用户、设置与审计 |
| `user` | 自助注册或被管理员创建的普通账号，只能访问自己的待办数据与会话 |

### 生命周期

| 能力 | 入口 | 说明 |
| --- | --- | --- |
| 初始化管理员 | 首次访问网页 / 环境变量 | 只在没有任何账号时可用，重复调用返回 409 |
| 注册 | 登录面板「注册」 | 可被管理员在系统设置中关闭 |
| 登录 | 登录面板 | 每次登录生成独立会话，记录 UA 与 IP |
| 修改密码 | 同步面板「修改密码」 | 校验当前密码；成功后吊销其他会话 |
| 忘记密码 | 登录面板「忘记密码？」 | 提交申请，管理员在后台发放临时密码（系统不发邮件） |
| 会话管理 | 同步面板「登录设备」 | 查看设备/IP/最近活跃，吊销单个或全部其他会话 |
| 邮箱验证 | 注册后自动发送 / 同步面板重发 | 可通过 `/verify?token=` 完成验证；默认发送器只写日志 |
| 停用账号 | 管理后台 → 用户 | 立即吊销全部会话，登录返回 `ACCOUNT_DISABLED` |
| 删除账号 | 管理后台 → 用户 | 级联清理清单、任务、墓碑、批次、会话与重置申请 |

安全约束：

- **登录保护**：同一账号连续失败达到阈值（默认 5 次）后锁定（默认 15 分钟）；同一 IP 5 分钟内失败超过 20 次触发限流，均返回 429 并带 `Retry-After`。
- **邮箱验证**：管理员可开启「要求邮箱验证」，开启后未验证账号调用同步接口返回 `EMAIL_NOT_VERIFIED`；登录、会话与重发验证仍可用。
- 不能停用、降级或删除自己；不能移除最后一个管理员（检查与写入在同一事务内完成，并发下也不会归零）。
- 密码 bcrypt 哈希，长度为 8 位以上且不超过 72 字节（bcrypt 上限）；登录与改密对超长输入直接拒绝，不会因截断而误判通过。
- Token 为 32 字节随机数，服务端只存 SHA-256。
- 响应统一带 `Content-Security-Policy`、`X-Content-Type-Options`、`X-Frame-Options` 等安全头；HTTP 服务设置了读写与空闲超时。
- 文本响应与静态资源按 `Accept-Encoding` 自动 gzip；Vite 哈希产物使用 `immutable` 长缓存。
- 会话有效期默认 30 天，可在系统设置调整为 1–365 天。
- 所有登录、密码、会话与后台操作写入审计日志。

## 管理后台

登录管理员账号后，从侧栏或同步面板进入 `/admin`（独立路由，普通用户会被拒绝）。

- **概览**：用户、管理员、停用、活跃会话、清单、任务、待处理重置计数。
- **用户**：搜索、分页、停用/启用、设为/取消管理员、重置密码、删除。
- **重置申请**：查看用户提交的忘记密码申请，发放临时密码后自动关闭申请并吊销旧会话。
- **系统设置**：站点名称、是否允许自助注册、是否要求邮箱验证、会话有效期、登录失败上限与锁定时长。
- **审计日志**：按动作筛选、分页查看操作者/对象/IP/时间。

页面沿用 `--ds-*` 设计变量（间距、颜色、圆角、动效），没有引入新的视觉体系；表格与工具栏在窄屏下横向滚动。

## 架构

```text
┌─────────────────────────────┐        HTTPS/JSON        ┌──────────────────────────┐
│ 浏览器（React 18 + TS）      │  POST /api/auth/*        │ Go 同步服务               │
│                             │  POST /api/sync          │  net/http + SQLite (WAL) │
│ localStorage  ←→  reducer   │ ───────────────────────► │  用户 / 会话 / 清单 /     │
│ Service Worker（app shell） │ ◄─────────────────────── │  任务 / 墓碑 / 批次       │
└─────────────────────────────┘   {cursor, changes}      └──────────────────────────┘
```

### 前端

- 状态集中在 `src/store.ts` 的 `todoReducer`，所有本地修改同时写入 `pending` 队列（键为 `list:<id>` / `task:<id>`，值为修订号）。
- `src/sync.ts` 负责同步 API 调用、收集待同步变更、生成 `batchId` 与响应校验。
- `src/api.ts` 封装初始化、账户、会话与管理后台接口，统一处理错误码。
- `src/Root.tsx` 在进入待办前检查 `/api/setup/status`，未初始化时展示 `SetupWizard`。
- `src/admin/AdminApp.tsx` 是独立的管理后台页面（`/admin`），包含概览、用户、重置申请、系统设置与审计。
- `src/useSync.ts` 负责登录态、在线状态、同步调度（登录后 400ms、有待同步项时 1200ms 防抖、页面重新可见时触发）。
- `src/backup.ts` 负责导出与导入校验；`src/recurrence.ts` 负责重复规则；`src/smart.ts` 定义智能清单。
- 样式集中在 `src/styles.css`，使用 `--ds-*` 设计变量（颜色、间距、字体、动效），不硬编码颜色与间距。

### 服务端

- `server/main.go`：路由、CORS、统一错误响应、分页、静态资源与 SPA 回退；支持 `--web` / `PORT` / `DB_PATH` 与管理员环境变量。
- `server/store.go`：SQLite 建表、bcrypt 密码哈希、SHA-256 会话令牌哈希、同步事务与 LWW 判定。
- `server/accounts.go`：旧库列迁移、系统设置、会话、密码重置申请、管理员用户操作与审计。
- `server/web_embed.go` / `web_none.go`：`-tags embedweb` 时内嵌前端产物，否则从磁盘目录读取。
- 数据库使用 WAL 日志与单连接（`SetMaxOpenConns(1)`），以单节点写入换取简单可靠。

### 技术栈

| 层 | 选型 |
| --- | --- |
| 前端框架 | React 18、TypeScript 5 |
| 构建/测试 | Vite 5、Vitest 2、Testing Library、ESLint 9 |
| 服务端 | Go 1.25、`net/http` |
| 存储 | SQLite（`modernc.org/sqlite`，纯 Go，无 CGO） |
| 鉴权 | bcrypt 密码哈希 + 随机 Bearer Token（服务端仅存 SHA-256） |
| 部署 | 单二进制（`go:embed`）+ Docker 多阶段构建 |
| Android | Kotlin 2.0、Jetpack Compose、OkHttp、WorkManager |
| iOS | SwiftUI、URLSession、XCTest |

## 目录结构

```text
.
├── index.html                 # 应用入口与 PWA 元信息
├── package.json               # 前端脚本与依赖（version 0.1.0）
├── vite.config.ts             # 开发端口 5173，/api 代理到 127.0.0.1:8080
├── vitest.config.ts
├── eslint.config.js
├── tsconfig*.json
├── public/
│   ├── manifest.webmanifest
│   ├── sw.js                  # Service Worker
│   └── icons/                 # PWA 与 Apple Touch 图标
├── src/
│   ├── main.tsx               # 路由：/admin → 管理后台，其余 → Root
│   ├── Root.tsx               # 首次启动检查与初始化引导
│   ├── SetupWizard.tsx        # 管理员初始化表单
│   ├── App.tsx                # 页面组合、提醒调度、删除撤销、视图分组
│   ├── api.ts                 # 账户/会话/管理后台 API 客户端
│   ├── admin/AdminApp.tsx     # 概览、用户、重置申请、设置、审计
│   ├── store.ts               # 本地状态、reducer、localStorage 迁移
│   ├── sync.ts                # 同步 API 客户端、变更收集
│   ├── useSync.ts             # 登录态与自动同步调度
│   ├── backup.ts              # 导出/导入校验
│   ├── recurrence.ts          # 重复规则与日期推进
│   ├── smart.ts               # 智能清单定义
│   ├── date.ts                # 日期键与格式化
│   ├── syncStatus.ts          # 同步状态文案
│   ├── styles.css             # --ds-* 设计变量与布局
│   ├── components/            # Sidebar / TaskView / TaskDetail / SyncPanel / ConfirmDialog / Icons
│   └── *.test.ts(x)           # Vitest：单元 + 主链路 + 初始化/后台/会话/验证（11 个文件 53 项）
├── server/
│   ├── go.mod / go.sum
│   ├── main.go                # HTTP 路由、CORS、统一错误、静态资源
│   ├── store.go               # SQLite、鉴权、同步与 LWW
│   ├── accounts.go            # 账户生命周期、会话、设置、审计
│   ├── web_embed.go           # -tags embedweb：内嵌前端
│   └── *_test.go              # Go 测试（41 个测试函数 / 64 个用例）
├── scripts/
│   ├── build.sh               # 构建内嵌前端的单二进制
│   └── start.sh               # 一键构建并启动
├── Dockerfile                 # 三阶段构建
├── docker-compose.yml         # 单服务 + SQLite 卷
├── clients/
│   ├── README.md              # 三端共用的 API 契约与客户端说明
│   ├── android/               # Kotlin + Jetpack Compose 工程
│   └── ios/                   # SwiftUI 工程与 XCTest
├── docs/
│   ├── README.md              # 文档索引
│   ├── api.md                 # 完整 API 文档
│   └── release-notes-v0.1.0.md
├── CHANGELOG.md
├── VERSION
└── LICENSE                    # GNU GPL v3
```

## 开发模式

### 环境要求

- Node.js 18+（推荐 20/22）与 npm
- Go 1.25+

### 前端开发模式

后端只提供 API，前端由 Vite 提供热更新；Vite 已将 `/api` 代理到 `127.0.0.1:8080`。

```bash
npm ci
npm run dev
```

另开终端启动同步服务：

```bash
cd server
go run .
```

访问 `http://localhost:5173`。未登录也可完整使用本地功能。

### 单端口生产模式

前端构建产物由 Go 服务直接托管，只需一个进程：

```bash
npm ci
npm run build

cd server
go run . --web ../dist
```

访问 `http://localhost:8080`。默认监听 `0.0.0.0:8080`，数据库为 `./todo.db`。

可用配置：

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `8080` | 监听端口 |
| `DB_PATH` | `./todo.db` | SQLite 文件路径 |
| `WEB_DIR` | `../dist` | 非内嵌构建时的前端目录（`--web` 优先） |
| `TODO_ADMIN_EMAIL` | 空 | 首次启动自动创建管理员邮箱 |
| `TODO_ADMIN_PASSWORD` | 空 | 配合上项使用，至少 8 位 |
| `TODO_SITE_NAME` | `To Do` | 自动初始化时的站点名称 |
| `CORS_ALLOWED_ORIGINS` | 空 | 跨域白名单，逗号分隔；空表示仅同源，`*` 表示放开所有来源 |
| `PUBLIC_BASE_URL` | `http://localhost:<PORT>` | 验证邮件链接使用的对外地址 |

### 常用脚本

```bash
npm run lint        # ESLint
npm run typecheck   # tsc -b
npm test            # Vitest（含 UI 主链路）
npm run test:server # Go 测试
```

### 原生客户端

Android（需要 JDK 17 与 Android SDK 34）：

```bash
cd clients/android
./gradlew :app:assembleDebug        # 产出 app/build/outputs/apk/debug/app-debug.apk
./gradlew :app:testDebugUnitTest    # 同步合并逻辑单测
./gradlew :app:connectedDebugAndroidTest  # 需要模拟器/真机
```

iOS（需要 macOS + Xcode 16）：

```bash
cd clients/ios
open TodoMobile.xcodeproj
```

两端的服务端地址、构建细节、测试结果与已知限制见 [clients/README.md](clients/README.md)。

## 数据模型与同步协议

### 实体

**清单 `lists`**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 客户端生成的唯一 ID |
| `name` | string | 名称 |
| `color` | string | 十六进制颜色 |
| `createdAt` / `updatedAt` | number | 毫秒时间戳 |

**任务 `tasks`**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 唯一 ID |
| `listId` | string | 所属清单，必须存在 |
| `title` | string | 标题 |
| `completed` | boolean | 是否完成 |
| `createdAt` / `updatedAt` | number | 毫秒时间戳 |
| `completedAt` | number \| null | 完成时间 |
| `important` | boolean | 是否重要 |
| `dueDate` | string \| null | 截止日期，`YYYY-MM-DD` |
| `myDayDate` | string \| null | 我的一天的日期键 |
| `reminderAt` | number \| null | 提醒时间，毫秒时间戳 |
| `recurrence` | object \| null | `{kind:'daily'\|'weekdays'\|'weekly'\|'monthly'\|'yearly'}` 或 `{kind:'custom',interval:1..999,unit:'day'\|'week'\|'month'\|'year'}` |

**墓碑 `tombstones`**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `entity` | `list` \| `task` | 被删除实体类型 |
| `id` | string | 被删除实体 ID |
| `deletedAt` | number | 删除时间，毫秒时间戳 |

服务端对应表均带 `user_id` 与 `seq`，主键为 `(user_id, id)` 与 `(user_id, entity, entity_id)`。

### 鉴权

| 接口组 | 方法 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| `/api/health` | GET | 否 | 健康检查，返回 `{"ok":true}` |
| `/api/setup/status`、`/api/setup/init` | GET / POST | 否 | 首次初始化管理员 |
| `/api/auth/register`、`/api/auth/login` | POST | 否 | `{email,password}` → `{token,email,role,user}` |
| `/api/auth/logout`、`me`、`password`、`forgot` | POST / GET | 部分 | 注销、当前用户、改密、找回申请 |
| `/api/sessions`、`/api/sessions/{id}` | GET / DELETE | Bearer | 会话列表、吊销 |
| `/api/sync` | POST | Bearer | 增量同步 |
| `/api/admin/*` | GET / POST / PUT / PATCH / DELETE | Bearer + admin | 用户、设置、审计、重置申请、统计 |

完整字段、状态码与示例见 [docs/api.md](docs/api.md)。

统一错误格式（`code` 稳定，`error` 面向人类）：

```json
{ "error": "invalid cursor", "code": "INVALID_CURSOR" }
```

管理后台列表统一支持 `limit`（1–100，默认 20）与 `offset`（≥0），响应带 `total`。
同步批次以 `batchId` 幂等；其他写接口不做隐式去重。

会话默认 30 天过期；服务端只保存令牌的 SHA-256，密码使用 bcrypt。

### seq 游标

- 每个用户在 `users.seq` 中维护自己的单调递增计数，每次被接受的写入（清单、任务、墓碑）都会 `seq++`。
- 客户端保存上次响应中的 `cursor`，请求时回传；服务端返回所有 `seq > cursor` 的记录（包含本批刚写入的记录）。
- 响应中的 `cursor` 为该用户当前最大 `seq`，客户端持久化后用于下次增量拉取。
- 请求 `cursor` 必须为 `>= 0` 的整数，否则返回 400。

### 墓碑

- 删除不以“物理删除”同步，而是提交墓碑，其他设备据此删除本地记录。
- 删除清单时客户端会同时为清单内任务生成墓碑，服务端逐条处理。
- 墓碑同样带 `seq`，会出现在增量结果中。

### LWW（最后写入胜出）

服务端按毫秒时间戳比较客户端记录，规则如下：

1. 墓碑删除时间 `deletedAt >= 记录 updatedAt`：删除生效，忽略该写入。
2. 记录 `updatedAt > 墓碑 deletedAt`：记录存活，并移除旧墓碑（“复活”）。
3. 已存在行 `updatedAt >= 传入 updatedAt`：忽略传入（相同时间戳视为旧数据）。
4. 已存在墓碑 `deletedAt >= 传入 deletedAt`：忽略重复删除。

任务的父清单必须已存在（同批次先处理 `lists`），否则该任务被跳过，避免产生孤儿数据。

### 幂等

- 每次同步请求必须携带 `batchId`（去空格后 1–128 字符）。
- 服务端在 `sync_batches (user_id, batch_id)` 记录已处理批次。
- 重放同一 `batchId` 时跳过全部写入，但仍返回基于请求 `cursor` 的增量数据，客户端可安全重试。
- 整批写入在一个事务内完成：要么全部应用，要么全部回滚。

### 请求与响应示例

```json
POST /api/sync
{
  "cursor": 12,
  "batchId": "3f2c1d9e-8a4b-4f6e-9c1d-2b7a5e0f8c11",
  "changes": {
    "lists": [],
    "tasks": [
      {
        "id": "task_abc",
        "listId": "list_xyz",
        "title": "写周报",
        "completed": false,
        "createdAt": 1765756800000,
        "updatedAt": 1765756800000,
        "completedAt": null,
        "important": true,
        "dueDate": "2026-12-16",
        "myDayDate": null,
        "reminderAt": null,
        "recurrence": { "kind": "weekly" }
      }
    ],
    "tombstones": []
  }
}
```

```json
{
  "cursor": 13,
  "lists": [],
  "tasks": [ /* seq > 12 的任务 */ ],
  "tombstones": []
}
```

### 冲突与限制

- LWW 完全依赖客户端设备时钟；设备时间偏差可能导致新编辑被旧记录覆盖，或已删除记录被“复活”。
- 服务端不提供字段级合并，也没有向量时钟或服务端时间仲裁。
- 客户端会用 `pending` 修订号快照保护尚未确认的本地修改，但同一实体的并发编辑仍以时间戳决胜。

## 部署

### 单二进制 + systemd（推荐）

服务端为纯 Go、无 CGO 依赖。`npm run build:binary` 会把前端产物内嵌进二进制，部署时只需要一个可执行文件和一个可写的数据库目录。

```bash
npm ci
npm run build:binary     # 产物：bin/todo-sync（已内嵌前端）
```

目录示例：

```text
/srv/todo/todo-sync
/var/lib/todo/todo.db
```

`/etc/systemd/system/todo-sync.service`：

```ini
[Unit]
Description=To Do sync service
After=network.target

[Service]
Type=simple
User=todo
Group=todo
WorkingDirectory=/srv/todo
Environment=PORT=8080
Environment=DB_PATH=/var/lib/todo/todo.db
ExecStart=/srv/todo/todo-sync
Restart=on-failure
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now todo-sync
```

注意事项：

- SQLite 处于 WAL 模式，`DB_PATH` 所在目录必须可写（会生成 `-wal` / `-shm` 文件）。
- 备份时同时保留数据库文件与其 WAL 文件，或先停服务再复制。
- 生产环境建议置于 HTTPS 反向代理之后。
- 单二进制模式忽略 `WEB_DIR`；若需要从磁盘加载前端，用默认构建（不带 `-tags embedweb`）并指定 `--web` / `WEB_DIR`。

### Docker Compose

仓库自带 [Dockerfile](Dockerfile) 与 [docker-compose.yml](docker-compose.yml)：三阶段构建（Node 构建前端 → Go 内嵌编译 → Alpine 运行时），以非 root 用户运行，SQLite 存在命名卷。

```bash
docker compose up -d --build
```

- 首次打开 `http://localhost:8080` 完成管理员初始化；也可设置 `TODO_ADMIN_EMAIL` / `TODO_ADMIN_PASSWORD` 自动创建。
- 数据卷：`todo-data`，容器内路径 `/data/todo.db`。
- 健康检查：`GET /api/health`。
- 说明：本仓库的提交环境没有 Docker，compose 文件只做了 YAML 结构校验；同一份构建流程已通过 `scripts/build.sh` 与单二进制冒烟测试验证。

## 导出与导入

- 入口：同步面板中的“导出备份 / 导入备份”。
- 导出格式：

```json
{
  "app": "microsoft-todo-web",
  "schemaVersion": 4,
  "exportedAt": "2026-12-15T00:00:00.000Z",
  "lists": [],
  "tasks": [],
  "tombstones": []
}
```

- 导入规则：
  - 文件不超过 10 MB，必须是合法 JSON。
  - `schemaVersion` 高于 4 时拒绝导入。
  - 校验清单/任务 `id` 唯一、任务必须引用存在的清单、标题与名称非空。
  - 同一文件中被墓碑标记的记录不会作为活动数据导入。
  - 导入为整体替换：清空当前本地数据，写入备份内容，并全部标记为待同步（登录后会推送到服务端）。

## 版本

- 当前版本：`0.1.0`（[VERSION](VERSION)）
- 前端 `package.json` 的 `version` 同为 `0.1.0`
- 变更记录：[CHANGELOG.md](CHANGELOG.md)
- 发布说明：[docs/release-notes-v0.1.0.md](docs/release-notes-v0.1.0.md)

## 已知限制

- **LWW 依赖设备时钟**：时间戳由客户端生成，设备时间不准会导致冲突判定错误。
- **CORS 默认仅同源**：跨域需配置 `CORS_ALLOWED_ORIGINS` 白名单；`*` 仅用于演示。
- **账号能力边界**：没有邮箱真实性校验之外的邮箱服务集成（默认发送器写日志）、验证码与 Token 吊销列表；登录限流与锁定为单实例内存 + 数据库计数，多实例部署时不共享 IP 限流窗口；找回密码依赖管理员在后台发放临时密码（不发送邮件）。
- **单节点 SQLite**：单连接写入，不支持多实例水平扩展；数据库文件损坏需从备份恢复。
- **深色主题未做**：当前仅浅色主题。
- **后台推送未做**：提醒依赖页面打开时的定时检查，关闭页面后不会提醒。
- **原生端能力有限**：Android 与 iOS 已实现登录、清单/任务、完成与删除、离线缓存与增量同步；提醒通知、导入导出、附件、子步骤、标签与清单共享尚未实现。iOS 工程在本环境未编译（无 Xcode），只在源码层面做了语法自检。
- **原生端后台同步**：Android 依赖 WorkManager（系统最小 15 分钟），iOS 仅在回到前台时同步，未接 BGTaskScheduler。
- **原生端未接入新账户能力**：改密、找回、会话列表与管理后台目前只在 Web 端提供；原生端仍可登录并正常同步。
- **未实现的能力**：任务搜索、标签、附件、清单共享、子步骤。
- **端到端脚本不在仓库内**：交付记录中的 E2E 断言无法在本仓库直接复跑（见下节）。

## 许可证

本项目使用 **GNU General Public License v3.0**，完整条文见 [LICENSE](LICENSE)。以该文件为准。

## AI 协作开发

### AI 开发说明

本仓库的代码与文档由 AI Agent 在人工需求拆解、约束设定与验收下完成，采用“AI 生成 + 人工复核”的协作方式。AI 参与范围包括：

- 前端状态模型、同步客户端、重复规则、备份校验与界面实现。
- Go 同步服务的数据模型、事务化同步、LWW 判定、幂等批次与测试。
- Android（Kotlin + Compose）与 iOS（SwiftUI）客户端的源码、Xcode 工程与三端测试。
- README、CHANGELOG、VERSION、docs 与发布说明的整理。

人工负责需求边界、数据契约确认、代码审查与最终提交。AI 不对生产环境表现作任何保证。

### 测试与 lint 情况

以下为 2026-12-15 在本仓库实际运行的结果，可用对应命令复现：

| 项目 | 命令 | 结果 |
| --- | --- | --- |
| 前端单元 + UI 测试 | `npm test` | 11 个测试文件、**53 项全部通过** |
| Go 测试 | `npm run test:server`（`go test ./...`） | **41 个测试函数、64 个用例全部通过** |
| Lint | `npm run lint` | 无错误 |
| 类型检查 | `npm run typecheck` | 通过 |
| 生产构建 | `npm run build` | 成功（Vite 5） |
| 单二进制构建与冒烟 | `npm run build:binary` + 直接运行 | 成功：内嵌首页、初始化、登录、后台统计、错误码均验证 |
| Android Debug 构建 | `./gradlew :app:assembleDebug` | 成功（AGP 8.5.2 / Gradle 8.7 / JDK 17） |
| Android JVM 单测 | `./gradlew :app:testDebugUnitTest` | **5/5 通过** |
| Android UI 测试 | `./gradlew :app:assembleDebugAndroidTest` | 编译成功；`connectedDebugAndroidTest` **未执行**（环境无 `/dev/kvm`） |
| iOS 编译 / 测试 | `xcodebuild` | **未执行**（环境无 Xcode）；仅用 `swiftc -parse` 做语法自检 |
| 端到端回归 | 交付记录 | **47 项断言**；仓库未包含 e2e 脚本，本次未复跑，需人工复核 |

前端测试覆盖：重复规则与月末钳制、备份导出/导入校验、reducer 的待同步标记/墓碑/级联删除/重复任务推进/远端合并保护、变更收集与快照清理；UI 覆盖登录成功/失败、创建清单、完成任务进入待同步队列、离线写入后恢复在线自动补传、导出与导入、首次初始化向导、管理后台（概览/用户/设置/审计/重置申请/权限拦截）、登录设备吊销、邮箱验证落地页。

Go 测试覆盖：注册登录与未授权访问、注册/登录失败分支、初始化管理员与重复初始化、推送与增量拉取、墓碑删除/传播与复活、LWW 忽略旧记录与同时间戳、批次幂等、跨用户隔离（数据、batchId、cursor）、孤儿任务跳过、非法 cursor/batchId、改密与会话吊销、忘记密码与管理员重置、停用/删除/角色变更、最后一个管理员与自我操作保护、系统设置与注册开关、审计日志与分页边界、统一错误码、登录锁定与解锁、IP 限流、邮箱验证（签发/重发/单次使用/同步拦截）、CORS 白名单与默认拒绝。


### 需人工复核点

1. 同步冲突：设备时钟漂移下的 LWW 行为，尤其是“删除 vs 编辑”同刻竞争。
2. 鉴权与传输安全：CORS 白名单、Token 有效期、邮箱验证开关、登录锁定与 IP 限流的参数是否匹配实际流量。
3. 部署形态：SQLite 单节点与 WAL 备份恢复流程是否符合实际运维要求。
4. 提醒可靠性：仅页面打开时检查，是否需要 Service Worker 推送或原生端补齐。
5. 时区与日期边界：`YYYY-MM-DD` 日期键在跨时区、跨夏令时场景下的表现。
6. 导入导出：大体量数据、异常 JSON 与版本兼容性的手工回归。
7. 端到端 47 项断言：仓库未附带脚本，需要在具备环境后重新执行并留档。
8. 原生端：Android 与 iOS 已按同一契约实现；iOS 需在有 Xcode 的机器上首次编译与签名，Android Compose UI 测试需在模拟器/真机上补跑。
