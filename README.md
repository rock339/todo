# To Do · 待办清单

一个对标 Microsoft To Do 的离线优先待办应用：浏览器端可独立使用，登录后通过 Go 同步服务在多设备之间增量同步。

当前版本：**0.1.0**（见 [VERSION](VERSION) 与 [CHANGELOG.md](CHANGELOG.md)）

## 简介

本仓库包含一个可直接部署的 Web 应用（PWA）、一个轻量同步服务，以及 Android / iOS 两个原生客户端：

- 前端：React 18 + TypeScript + Vite，数据落在 `localStorage`，无网络时功能完整可用。
- 服务端：Go `net/http` + SQLite（纯 Go 驱动，无需 CGO），提供注册、登录与增量同步接口。
- 同步模型：按用户维护单调递增的 `seq` 游标，客户端推送变更并拉取增量；删除使用墓碑，冲突按最后写入胜出（LWW），批次以 `batchId` 幂等。
- 原生端：Android 用 Kotlin + Jetpack Compose，iOS 用 SwiftUI，均复用同一份契约与离线优先策略，详见 [clients/README.md](clients/README.md)。

项目默认中文界面，面向桌面与移动浏览器。

## 三端

| 端 | 技术栈 | 位置 | 状态 |
| --- | --- | --- | --- |
| Web | React 18 + TypeScript + Vite（PWA） | `src/`、`public/` | 已构建、24 项测试通过 |
| Android | Kotlin 2.0 + Jetpack Compose + OkHttp + WorkManager | `clients/android/` | `assembleDebug` 成功；JVM 单测 5/5；Compose UI 测试已编译未运行 |
| iOS | SwiftUI + URLSession + XCTest | `clients/ios/` | 源码与 Xcode 工程齐备；本环境无 Xcode，**未编译**（仅语法级自检） |

三端共用同一套 API 契约：`/api/auth/register`、`/api/auth/login`、`/api/sync`，包含 `seq` 游标、墓碑、LWW、`batchId` 幂等与孤儿任务保护。
完整字段、错误码与客户端合并规则见 [clients/README.md](clients/README.md)。

- Android 默认连接 `http://10.0.2.2:8080`（模拟器访问宿主机），可用 `-Ptodo.apiBaseUrl=...` 覆盖。
- iOS 默认连接 `http://127.0.0.1:8080`，可在 `clients/ios/Config/Info.plist` 的 `TodoAPIBaseURL` 修改。
- 两端均支持不登录离线使用，登录后把本地待同步队列增量上传。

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

- 所有数据先写入 `localStorage`（键 `microsoft-todo-web:v4`），断网可正常增删改查。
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
- `src/sync.ts` 负责 API 调用、收集待同步变更、生成 `batchId` 与响应校验。
- `src/useSync.ts` 负责登录态、在线状态、同步调度（登录后 400ms、有待同步项时 1200ms 防抖、页面重新可见时触发）。
- `src/backup.ts` 负责导出与导入校验；`src/recurrence.ts` 负责重复规则；`src/smart.ts` 定义智能清单。
- 样式集中在 `src/styles.css`，使用 `--ds-*` 设计变量（颜色、间距、字体、动效），不硬编码颜色与间距。

### 服务端

- `server/main.go`：路由、CORS、请求体大小限制（8 MiB）、静态资源与 SPA 回退、`--web` / `PORT` / `DB_PATH` 配置。
- `server/store.go`：SQLite 建表、bcrypt 密码哈希、SHA-256 会话令牌哈希、同步事务与 LWW 判定。
- 数据库使用 WAL 日志与单连接（`SetMaxOpenConns(1)`），以单节点写入换取简单可靠。

### 技术栈

| 层 | 选型 |
| --- | --- |
| 前端框架 | React 18、TypeScript 5 |
| 构建/测试 | Vite 5、Vitest 2、ESLint 9 |
| 服务端 | Go 1.25、`net/http` |
| 存储 | SQLite（`modernc.org/sqlite`，纯 Go，无 CGO） |
| 鉴权 | bcrypt 密码哈希 + 随机 Bearer Token（服务端仅存 SHA-256） |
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
│   ├── main.tsx
│   ├── App.tsx                # 页面组合、提醒调度、删除撤销、视图分组
│   ├── store.ts               # 本地状态、reducer、localStorage 迁移
│   ├── sync.ts                # API 客户端、变更收集
│   ├── useSync.ts             # 登录态与自动同步调度
│   ├── backup.ts              # 导出/导入校验
│   ├── recurrence.ts          # 重复规则与日期推进
│   ├── smart.ts               # 智能清单定义
│   ├── date.ts                # 日期键与格式化
│   ├── syncStatus.ts          # 同步状态文案
│   ├── styles.css             # --ds-* 设计变量与布局
│   ├── components/            # Sidebar / TaskView / TaskDetail / SyncPanel / ConfirmDialog / Icons
│   ├── app.test.tsx           # 主链路 UI 测试（登录/清单/完成/离线补传/导入导出）
│   └── *.test.ts              # Vitest 单元测试（5 个文件 24 项）
├── server/
│   ├── go.mod / go.sum
│   ├── main.go                # HTTP 路由、CORS、静态资源
│   ├── store.go               # SQLite、鉴权、同步与 LWW
│   └── *_test.go              # Go 测试（14 个测试函数 / 24 个用例）
├── clients/
│   ├── README.md              # 三端共用的 API 契约与客户端说明
│   ├── android/               # Kotlin + Jetpack Compose 工程
│   └── ios/                   # SwiftUI 工程与 XCTest
├── docs/
│   ├── README.md              # 文档索引
│   └── release-notes-v0.1.0.md
├── CHANGELOG.md
├── VERSION
└── LICENSE                    # GNU GPL v3
```

## 快速开始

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
| `WEB_DIR` | `../dist` | 前端构建目录（`--web` 优先） |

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

| 接口 | 方法 | 说明 |
| --- | --- | --- |
| `/api/health` | GET | 健康检查，返回 `{"ok":true}` |
| `/api/auth/register` | POST | `{email,password}` → `{token,email}`；密码至少 8 字符 |
| `/api/auth/login` | POST | `{email,password}` → `{token,email}` |
| `/api/sync` | POST | 需要 `Authorization: Bearer <token>` |

会话 30 天过期；服务端只保存令牌的 SHA-256，密码使用 bcrypt。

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

服务端为纯 Go、无 CGO 依赖，可直接交叉编译为单文件；前端 `dist` 作为静态目录随二进制部署。

```bash
npm ci && npm run build
cd server
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o todo-sync .
```

目录示例：

```text
/srv/todo/
├── todo-sync
└── dist/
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
Environment=WEB_DIR=/srv/todo/dist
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

### Docker（示例，仓库未附带 Dockerfile）

可按“Node 构建前端 + Go 构建二进制 + 运行时镜像”的两阶段方式自行封装，运行参数与单二进制一致（`PORT`、`DB_PATH`、`WEB_DIR`），并将数据库目录挂载为卷。该示例未随仓库提供，也未在 CI 中验证。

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
- **CORS 为演示放开**：服务端对所有来源返回 `Access-Control-Allow-Origin: *`，生产部署应改为白名单或同源访问。
- **账号能力不完整**：没有 Token 吊销、修改密码、找回密码、邮箱验证与登录限流。
- **单节点 SQLite**：单连接写入，不支持多实例水平扩展；数据库文件损坏需从备份恢复。
- **深色主题未做**：当前仅浅色主题。
- **后台推送未做**：提醒依赖页面打开时的定时检查，关闭页面后不会提醒。
- **原生端能力有限**：Android 与 iOS 已实现登录、清单/任务、完成与删除、离线缓存与增量同步；提醒通知、导入导出、附件、子步骤、标签与清单共享尚未实现。iOS 工程在本环境未编译（无 Xcode），只在源码层面做了语法自检。
- **原生端后台同步**：Android 依赖 WorkManager（系统最小 15 分钟），iOS 仅在回到前台时同步，未接 BGTaskScheduler。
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
| 前端单元 + UI 测试 | `npm test` | 5 个测试文件、**24 项全部通过**（原 18 项 + 新增 6 项主链路 UI） |
| Go 测试 | `npm run test:server`（`go test ./...`） | **14 个测试函数、24 个用例全部通过** |
| Lint | `npm run lint` | 无错误 |
| 类型检查 | `npm run typecheck` | 通过 |
| 生产构建 | `npm run build` | 成功（Vite 5） |
| Android Debug 构建 | `./gradlew :app:assembleDebug` | 成功（AGP 8.5.2 / Gradle 8.7 / JDK 17） |
| Android JVM 单测 | `./gradlew :app:testDebugUnitTest` | **5/5 通过** |
| Android UI 测试 | `./gradlew :app:assembleDebugAndroidTest` | 编译成功；`connectedDebugAndroidTest` **未执行**（环境无 `/dev/kvm`） |
| iOS 编译 / 测试 | `xcodebuild` | **未执行**（环境无 Xcode）；仅用 `swiftc -parse` 做语法自检 |
| 端到端回归 | 交付记录 | **47 项断言**；仓库未包含 e2e 脚本，本次未复跑，需人工复核 |

前端测试覆盖：重复规则与月末钳制、备份导出/导入校验、reducer 的待同步标记/墓碑/级联删除/重复任务推进/远端合并保护、变更收集与快照清理；新增 UI 主链路覆盖登录成功/失败、创建清单、完成任务进入待同步队列、离线写入后恢复在线自动补传、导出与导入。

Go 测试覆盖：注册登录与未授权访问、注册/登录失败分支、推送与增量拉取、墓碑删除/传播与复活、LWW 忽略旧记录与同时间戳、批次幂等、跨用户隔离（数据、batchId、cursor）、孤儿任务跳过、非法 cursor/batchId。


### 需人工复核点

1. 同步冲突：设备时钟漂移下的 LWW 行为，尤其是“删除 vs 编辑”同刻竞争。
2. 鉴权与传输安全：`*` CORS、Token 30 天有效期、无吊销/改密/找回、无限流。
3. 部署形态：SQLite 单节点与 WAL 备份恢复流程是否符合实际运维要求。
4. 提醒可靠性：仅页面打开时检查，是否需要 Service Worker 推送或原生端补齐。
5. 时区与日期边界：`YYYY-MM-DD` 日期键在跨时区、跨夏令时场景下的表现。
6. 导入导出：大体量数据、异常 JSON 与版本兼容性的手工回归。
7. 端到端 47 项断言：仓库未附带脚本，需要在具备环境后重新执行并留档。
8. 原生端：Android 与 iOS 已按同一契约实现；iOS 需在有 Xcode 的机器上首次编译与签名，Android Compose UI 测试需在模拟器/真机上补跑。
