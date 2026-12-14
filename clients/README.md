# 三端客户端与同步契约

本文件是 Web、Android、iOS 共用的一份 API 契约说明，也是 `clients/` 下两个原生客户端的实现依据。
契约的唯一权威来源是 `server/main.go` 与 `server/store.go`；客户端没有新增任何端点或字段。

```text
clients/
├── README.md            # 本文件：API 契约 + 两端说明
├── android/             # Kotlin + Jetpack Compose
│   ├── settings.gradle.kts / build.gradle.kts / gradle.properties
│   ├── gradle/wrapper/  # Gradle 8.7 wrapper（含 jar）
│   └── app/src/
│       ├── main/        # App 源码、Manifest、资源
│       ├── test/        # JVM 单测（同步合并逻辑）
│       └── androidTest/ # Compose UI 测试
└── ios/                 # SwiftUI
    ├── TodoMobile.xcodeproj/
    ├── Config/Info.plist
    ├── TodoMobile/      # App 源码与 Assets
    └── TodoMobileTests/ # XCTest（登录状态机、同步合并）
```

---

## 1. 服务端 API

基础地址由部署决定（Go 服务默认 `http://0.0.0.0:8080`）。所有请求与响应均为 JSON，请求体上限 8 MiB。

| 接口 | 方法 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| `/api/health` | GET | 否 | 返回 `{"ok":true}` |
| `/api/auth/register` | POST | 否 | `{email,password}` → `{token,email}` |
| `/api/auth/login` | POST | 否 | `{email,password}` → `{token,email}` |
| `/api/sync` | POST | Bearer | 推送变更 + 拉取增量 |

### 1.1 注册与登录

请求：

```json
{ "email": "me@example.com", "password": "12345678" }
```

成功响应（HTTP 200）：

```json
{ "token": "<64 位十六进制>", "email": "me@example.com" }
```

约定：

- 邮箱会做 `trim + 小写` 归一化，必须匹配 `^[^\s@]+@[^\s@]+\.[^\s@]+$` 且不超过 254 字符。
- 密码按 Unicode 字符数至少 8 位，服务端用 bcrypt 存储。
- Token 为 32 字节随机数的十六进制，服务端只保存其 SHA-256；会话 30 天过期。
- 登录每次都会签发新 Token，旧 Token 不吊销。

失败响应：

| 场景 | 状态码 | `error` |
| --- | --- | --- |
| 邮箱格式非法 | 400 | `invalid email` |
| 密码不足 8 位 | 400 | `password must be at least 8 characters` |
| 请求体不是合法 JSON | 400 | `invalid json` |
| 邮箱已注册 | 409 | `email already registered` |
| 登录邮箱或密码错误 | 401 | `unauthorized` |
| 非 POST 方法 | 405 | `method not allowed` |

### 1.2 同步请求

`POST /api/sync`，必须携带 `Authorization: Bearer <token>`：

```json
{
  "cursor": 12,
  "batchId": "3f2c1d9e-8a4b-4f6e-9c1d-2b7a5e0f8c11",
  "changes": {
    "lists": [],
    "tasks": [],
    "tombstones": []
  }
}
```

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| `cursor` | number | 必须为 `>= 0` 的整数；负值返回 400 `invalid cursor` |
| `batchId` | string | `trim` 后 1–128 字符；空串或超长返回 400 `invalid batchId` |
| `changes.lists` | array | 清单 upsert |
| `changes.tasks` | array | 任务 upsert |
| `changes.tombstones` | array | 删除记录 |

响应（HTTP 200）：

```json
{
  "cursor": 13,
  "lists": [],
  "tasks": [],
  "tombstones": []
}
```

`lists` / `tasks` / `tombstones` 返回所有 `seq > 请求 cursor` 的记录，包含本批次刚写入的记录。
响应 `cursor` 是该用户当前最大 `seq`，客户端必须持久化并在下次请求时回传。

### 1.3 实体结构

**清单**

```json
{ "id": "list_1", "name": "工作", "color": "#2564cf", "createdAt": 1765756800000, "updatedAt": 1765756800000 }
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 客户端生成，非空 |
| `name` | string | 名称 |
| `color` | string | 十六进制色值，可为空串 |
| `createdAt` / `updatedAt` | number | 毫秒时间戳 |

**任务**

```json
{
  "id": "task_1",
  "listId": "list_1",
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
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `listId` | string | 必须指向已存在的清单 |
| `completed` | boolean | 是否完成 |
| `completedAt` | number \| null | 完成时间 |
| `important` | boolean | 是否重要 |
| `dueDate` | string \| null | `YYYY-MM-DD` 日期键 |
| `myDayDate` | string \| null | 加入「我的一天」时的本地日期键 |
| `reminderAt` | number \| null | 提醒时间（毫秒） |
| `recurrence` | object \| null | 见下 |

**重复规则**：服务端只校验是合法 JSON 对象，不理解语义。

```json
{ "kind": "daily" }
{ "kind": "custom", "interval": 2, "unit": "week" }
```

`kind` 取值 `daily | weekdays | weekly | monthly | yearly`；`custom` 的 `interval` 为 1–999，`unit` 为 `day | week | month | year`。

**墓碑**

```json
{ "entity": "task", "id": "task_1", "deletedAt": 1765756800000 }
```

`entity` 只接受 `list` 与 `task`，其他值会被忽略。

### 1.4 同步语义（必须按此实现）

**seq 游标**

- 每个用户在 `users.seq` 维护独立单调递增计数，每次被接受的写入（清单 / 任务 / 墓碑）都 `seq++`。
- 拉取条件为 `seq > cursor`；同一批写入的第一条记录的 `seq` 一定大于请求 cursor。
- 游标按用户隔离，不跨账号共享。

**墓碑与级联删除**

- 删除不是物理同步删除，而是提交墓碑；其他设备据此删除本地记录。
- 服务端删除清单时**不会**自动删除清单内任务；客户端删除清单时必须同时为清单内每个任务生成墓碑（三端均如此实现）。
- 收到清单墓碑的客户端要级联删除本地该清单下的任务。

**LWW（最后写入胜出）**

服务端按客户端提供的毫秒时间戳比较，规则按顺序判定：

1. 已存在墓碑且 `deletedAt >= 传入 updatedAt`：忽略该写入。
2. 已存在墓碑且 `deletedAt < 传入 updatedAt`：写入生效，并删除旧墓碑（“复活”）。
3. 已存在记录且 `现有 updatedAt >= 传入 updatedAt`：忽略传入（相等视为旧数据）。
4. 墓碑写入同理：`现有 deletedAt >= 传入 deletedAt` 时忽略。

**孤儿任务**

任务写入前会检查 `(user_id, listId)` 是否存在；不存在则静默跳过该任务（不报错）。
同一批次先处理 `lists` 再处理 `tasks`，因此新建清单与任务可以同批提交。

**幂等**

- 服务端在 `sync_batches (user_id, batch_id)` 记录已处理批次，幂等键按用户隔离。
- 重放同一 `batchId` 时跳过全部写入，但仍返回基于请求 cursor 的增量，客户端可安全重试。
- 整批写入在一个事务内完成，要么全部生效，要么全部回滚。

**错误**

| 场景 | 状态码 | `error` |
| --- | --- | --- |
| 缺少 / 无效 Bearer Token | 401 | `unauthorized` |
| JSON 非法 | 400 | `invalid json` |
| cursor 为负 | 400 | `invalid cursor` |
| batchId 为空或超过 128 字符 | 400 | `invalid batchId` |
| 非 POST | 405 | `method not allowed` |
| 其他服务端异常 | 500 | `internal error` |

---

## 2. 客户端共同约定

Android 与 iOS 使用同一套本地优先策略，与 Web 的 `src/store.ts` / `src/useSync.ts` 对齐：

1. **本地先写**：任何增删改立即写入本地缓存并进入待同步队列 `pending`（键为 `list:<id>` / `task:<id>`，值是该实体的修订号）。
2. **会话与游标**：`token`、`email`、`cursor`、`lastSyncAt` 与业务数据一起持久化。
3. **推送**：收集 `pending` 中仍存在的实体与墓碑，生成随机 `batchId`（UUID）后提交。本地已删除的实体只提交墓碑。
4. **拉取合并**：从 `pending` 中移除请求快照中“修订号未变”的键；请求期间被再次修改的实体保持本地版本，不被远端覆盖；应用远端记录与墓碑；最后清理孤儿任务与失效的 pending 键。
5. **401 处理**：清空本地会话与游标，保留本地数据，提示重新登录。
6. **登录**：把 cursor 置 0 后立即同步；本地离线期间的修改仍在 `pending` 中，会被一并上传。
7. **重复任务**：只存规则；完成时原任务推进到下一次日期，并生成一条已完成实例（新 id、`recurrence = null`），与 Web 一致。
8. **我的一天**：用设备本地日期键标记，跨天后清理过期标记。
9. **时钟依赖**：LWW 完全依赖设备时间，设备时间不准会导致冲突判定异常；三端均未做服务端时间仲裁。

### 能力矩阵

| 能力 | Web | Android | iOS |
| --- | --- | --- | --- |
| 邮箱注册 / 登录 | ✅ | ✅ | ✅ |
| 离线使用（不登录） | ✅ | ✅ | ✅ |
| 清单增删改 | ✅ | ✅ | ✅ |
| 任务新增 / 完成 / 删除 | ✅ | ✅ | ✅ |
| 任务标题 / 重要 / 截止日期 / 我的日子 / 重复 | ✅ | ✅ | ✅ |
| 智能清单（我的一天 / 重要 / 计划内） | ✅ | ✅ | ✅ |
| 增量同步 + 墓碑 + LWW + 幂等 | ✅ | ✅ | ✅ |
| 离线缓存 | localStorage | JSON 文件 | JSON 文件 |
| 后台同步 | SW / 页面定时 | WorkManager 15 分钟 + 前台恢复 | 前台恢复触发 |
| 账户与安全页 / 修改密码 / 会话吊销 | ✅ | ✅ | ✅ |
| 邮箱验证状态与重发 | ✅ | — | — |
| 应用角标、系统级提醒 | 浏览器通知 | 未实现 | 未实现 |
| 导入 / 导出 | ✅ | 未实现 | 未实现 |

> 原生端未实现的能力是本次范围外的最小化取舍，不影响同步契约。账户、会话、验证与管理后台的完整 HTTP 契约见 [../docs/api.md](../docs/api.md)。

---

## 3. Android 客户端

### 3.1 技术选型

| 层 | 选型 |
| --- | --- |
| 语言 / UI | Kotlin 2.0.21 + Jetpack Compose（BOM 2024.09.03，Material 3） |
| 构建 | AGP 8.5.2 + Gradle 8.7，`compileSdk/targetSdk 34`，`minSdk 26` |
| 网络 | OkHttp 4.12.0 + kotlinx.serialization 1.7.3 |
| 本地缓存 | `filesDir/todo-state.json`（整体读写，原子替换） |
| 后台同步 | WorkManager 2.9.1（15 分钟周期 + 联网约束 + 登录后立即任务） |
| 状态 | `StateFlow` + `TodoRepository`（单一数据源） |

### 3.2 目录

```text
app/src/main/java/com/todo/mobile/
├── TodoApplication.kt        # 仓库初始化 + 注册周期同步
├── MainActivity.kt           # 前台恢复触发同步
├── MainViewModel.kt
├── data/
│   ├── Models.kt             # 与服务端 JSON 一一对应
│   ├── SyncMerger.kt         # 纯逻辑：收集变更 / 合并增量（可单测）
│   ├── TodoRepository.kt     # 本地优先变更 + 同步编排
│   ├── ApiClient.kt          # 鉴权、同步、会话、改密
│   ├── LocalStore.kt         # JSON 缓存
│   ├── NetworkMonitor.kt     # 在线状态
│   ├── DateKeys.kt / Recurrence.kt
├── ui/
│   ├── TodoApp.kt            # 顶栏、导航、同步面板入口
│   ├── AccountScreen.kt      # 账户信息、改密、登录设备、退出登录
│   ├── screens/AuthScreen.kt
│   ├── screens/ListsScreen.kt
│   ├── screens/TasksScreen.kt
│   ├── TaskDetailSheet.kt / SyncSheet.kt / SyncStatus.kt
│   └── theme/Tokens.kt       # DS 设计变量（与 Web --ds-* 对应）
└── work/SyncScheduler.kt     # SyncWorker + 调度
```

### 3.3 构建与运行

前置：

- JDK 17
- Android SDK：`platforms;android-34`、`build-tools;34.0.0`、`platform-tools`
- 环境变量 `ANDROID_HOME`（或 `local.properties` 里的 `sdk.dir`）

```bash
cd clients/android

# 组装 Debug APK
./gradlew :app:assembleDebug
# 产物：app/build/outputs/apk/debug/app-debug.apk

# JVM 单测（同步合并逻辑）
./gradlew :app:testDebugUnitTest

# 编译 Compose UI 测试包（不运行）
./gradlew :app:assembleDebugAndroidTest

# 在模拟器/真机上运行 UI 测试
./gradlew :app:connectedDebugAndroidTest
```

服务端地址：

- 默认 `http://10.0.2.2:8080`，即 Android 模拟器访问宿主机 `127.0.0.1:8080`。
- 真机或局域网：`./gradlew :app:assembleDebug -Ptodo.apiBaseUrl=http://192.168.1.10:8080`。
- 明文 HTTP 仅对 `10.0.2.2`、`localhost`、`127.0.0.1` 放开（`res/xml/network_security_config.xml`），其他域名需 HTTPS 或自行加入白名单。

### 3.4 测试

| 类型 | 文件 | 用例数 | 结果 |
| --- | --- | --- | --- |
| JVM 单测 | `app/src/test/.../SyncMergerTest.kt` | 5 | **5/5 通过** |
| Compose UI | `app/src/androidTest/.../TodoUiTest.kt` | 6 | 编译通过；**未运行**（环境无 `/dev/kvm`，无法启动模拟器） |

JVM 单测覆盖：变更收集（记录 + 墓碑）、远端合并与 pending 清理、请求期间本地再修改的保护、清单墓碑级联、孤儿任务清理。

Compose UI 覆盖：登录表单提交、注册模式切换、清单与智能清单展示、点击圆圈完成任务、点击标题进入详情、账户页设备展示与吊销。

---

## 4. iOS 客户端

### 4.1 技术选型

| 层 | 选型 |
| --- | --- |
| 语言 / UI | Swift 5 语言模式 + SwiftUI（iOS 17+） |
| 工程 | Xcode 16 工程格式（`objectVersion = 77`，文件系统同步分组），App + Unit Test 两个 target |
| 网络 | `URLSession` + `async/await` + `Codable` |
| 本地缓存 | `Application Support/TodoMobile/state.json`（原子写） |
| 状态 | `@MainActor ObservableObject`（`AppStore`）+ 纯函数 `SyncMerger` |
| 测试 | XCTest（`TodoMobileTests`） |

### 4.2 目录

```text
ios/
├── TodoMobile.xcodeproj/project.pbxproj
├── Config/Info.plist                 # Bundle 配置、TodoAPIBaseURL、ATS 本地网络例外
├── TodoMobile/
│   ├── TodoMobileApp.swift           # 入口 + scenePhase 同步
│   ├── Design/DesignTokens.swift     # DS 设计变量
│   ├── Models/{Models,DateKeys,RecurrenceRules}.swift
│   ├── Networking/APIClient.swift
│   ├── Store/{AppStore,SyncMerger,StatePersistence}.swift
│   ├── Views/{RootView,AuthView,MainView,ListsView,TasksView,TaskDetailView,SyncSheetView,AccountView,Components}.swift
│   └── Assets.xcassets
└── TodoMobileTests/{LoginStateTests,SyncMergerTests}.swift
```

### 4.3 运行（需要 macOS + Xcode 16）

```bash
cd clients/ios
open TodoMobile.xcodeproj
```

- 选择 `TodoMobile` scheme，配置开发者 Team 后运行到 iOS 17+ 模拟器。
- 服务端地址在 `Config/Info.plist` 的 `TodoAPIBaseURL`，默认 `http://127.0.0.1:8080`（模拟器可直接访问宿主机）。
- 真机调试请改成局域网地址，并在 `NSAppTransportSecurity` 中追加对应域名的明文例外，或改用 HTTPS。
- 测试：`Product → Test`（或 `xcodebuild test -scheme TodoMobile -destination 'platform=iOS Simulator,name=iPhone 15'`）。

### 4.4 状态：**未编译、未运行**

本环境（Linux，无 Xcode / iOS SDK / 模拟器）无法构建或运行 iOS 工程。已做的验证：

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 全部 Swift 源码语法解析 | `swiftc -parse`（Swift 6.0.3 Linux 工具链） | 通过（20 个文件，仅有工具链缺 libc 的告警） |
| 工程文件结构 | 花括号/圆括号配对、对象 ID 长度 24 位 | 通过 |
| `Info.plist` | XML 结构检查 | 通过 |

未能执行：

- `xcodebuild build`、`xcodebuild test`：环境无 Xcode。
- 尝试用 Linux SwiftPM 运行纯逻辑 XCTest，失败于缺少系统链接器与 libc 头文件（`ld` 不存在、`sys/param.h` 缺失），且 `@Published` 依赖的 Combine 在 Linux 不可用。
- 因此 `TodoMobileTests` 中的 17 个 XCTest 用例**仅通过语法解析，未执行**。

账户与安全：iOS 在 `MainView` 左上角提供「账户与安全」入口，支持修改密码、查看/吊销登录设备与退出登录；协议实现见 `Networking/APIClient.swift` 与 `Store/AppStore.swift`。

---

## 5. 验证记录（本环境实测）

| 项目 | 命令 | 结果 |
| --- | --- | --- |
| Go 测试 | `cd server && go test ./...` | 通过：27 个测试函数 / 40 个用例 |
| Web 测试 | `npm test` | 通过：9 个文件 / 38 项 |
| Web 类型检查 | `npm run typecheck` | 通过 |
| Web Lint | `npm run lint` | 通过 |
| Android Debug 构建 | `./gradlew :app:assembleDebug` | 成功，产出 `app-debug.apk` |
| Android 单测 | `./gradlew :app:testDebugUnitTest` | 5/5 通过 |
| Android UI 测试编译 | `./gradlew :app:assembleDebugAndroidTest` | 成功，产出 `app-debug-androidTest.apk` |
| Android UI 测试运行 | `./gradlew connectedDebugAndroidTest` | 未执行（无 `/dev/kvm`，无模拟器） |
| iOS 语法解析 | `swiftc -parse` | 通过 |
| iOS 编译 / 测试 | `xcodebuild` | 未执行（无 Xcode） |

工具链版本：Temurin JDK 17.0.21.1+2、Android SDK Platform 34 / Build-Tools 34.0.0、Gradle 8.7、AGP 8.5.2、Kotlin 2.0.21、Swift 6.0.3（仅用于语法解析）。

---

## 6. 已知限制

- **iOS 未编译**：工程与源码按 Xcode 16 格式编写，但未在 Xcode 中构建过，首次打开可能需要调整签名 Team 或工程格式。
- **Android 无模拟器**：Compose UI 测试只验证了可编译，未在真实设备上断言渲染结果。
- **后台同步频率**：WorkManager 最小周期 15 分钟；iOS 只在回到前台时同步，未接入 BGTaskScheduler。
- **提醒**：原生端只保存并展示 `reminderAt`，未调度本地通知。
- **未实现的业务能力**：附件、子步骤、标签、清单共享、搜索、导入导出。
- **LWW 时钟依赖**、**IP 限流为单实例内存**（多实例不共享窗口）、**邮箱验证默认只写日志** 等服务端限制与 Web 版一致，客户端未额外补偿。
