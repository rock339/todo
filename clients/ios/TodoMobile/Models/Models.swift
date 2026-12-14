import Foundation

/// 与 server/store.go 的 List / Task / Tombstone JSON 结构一一对应。
struct TodoList: Codable, Identifiable, Hashable {
    let id: String
    var name: String
    var color: String
    var createdAt: Int64
    var updatedAt: Int64
}

/// 重复规则：{kind: daily|weekdays|weekly|monthly|yearly}
/// 或 {kind: "custom", interval: 1...999, unit: day|week|month|year}。
struct Recurrence: Codable, Hashable {
    var kind: String
    var interval: Int?
    var unit: String?
    /// 按月/按年推进时固化的"日"，避免 1/31→2/28→3/28 的月末漂移。
    var anchorDay: Int?

    init(kind: String, interval: Int? = nil, unit: String? = nil, anchorDay: Int? = nil) {
        self.kind = kind
        self.interval = interval
        self.unit = unit
        self.anchorDay = anchorDay
    }
}

struct TodoTask: Codable, Identifiable, Hashable {
    let id: String
    var listId: String
    var title: String
    var completed: Bool
    var createdAt: Int64
    var updatedAt: Int64
    var completedAt: Int64?
    var important: Bool
    var dueDate: String?
    var myDayDate: String?
    var reminderAt: Int64?
    var recurrence: Recurrence?

    init(
        id: String,
        listId: String,
        title: String,
        completed: Bool = false,
        createdAt: Int64,
        updatedAt: Int64,
        completedAt: Int64? = nil,
        important: Bool = false,
        dueDate: String? = nil,
        myDayDate: String? = nil,
        reminderAt: Int64? = nil,
        recurrence: Recurrence? = nil
    ) {
        self.id = id
        self.listId = listId
        self.title = title
        self.completed = completed
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.completedAt = completedAt
        self.important = important
        self.dueDate = dueDate
        self.myDayDate = myDayDate
        self.reminderAt = reminderAt
        self.recurrence = recurrence
    }
}

struct Tombstone: Codable, Hashable {
    var entity: String
    var id: String
    var deletedAt: Int64
}

struct Session: Codable, Hashable {
    var token: String
    var email: String
    var role: String? = nil
    var emailVerified: Bool? = nil
}

/// 一次登录会话；id 是 Token 的 SHA-256，不是 Token 本身。
struct SessionInfo: Codable, Identifiable, Hashable {
    let id: String
    var createdAt: Int64 = 0
    var lastSeenAt: Int64 = 0
    var expiresAt: Int64 = 0
    var userAgent: String = ""
    var ip: String = ""
    var current: Bool = false
}

/// 本地持久化的完整状态，写入 Application Support/TodoMobile/state.json。
struct AppState: Codable {
    var lists: [TodoList] = []
    var tasks: [TodoTask] = []
    var tombstones: [Tombstone] = []
    var pending: [String: Int64] = [:]
    var changeSeq: Int64 = 0
    var cursor: Int64 = 0
    var session: Session? = nil
    var offlineMode: Bool = false
    var lastSyncAt: Int64? = nil

    static let empty = AppState()
}

struct SyncChanges: Codable {
    var lists: [TodoList] = []
    var tasks: [TodoTask] = []
    var tombstones: [Tombstone] = []
}

struct SyncRequest: Codable {
    var cursor: Int64
    var batchId: String
    var changes: SyncChanges
}

struct SyncResponse: Codable {
    var cursor: Int64
    var lists: [TodoList] = []
    var tasks: [TodoTask] = []
    var tombstones: [Tombstone] = []
}

struct AuthRequest: Codable {
    var email: String
    var password: String
}

struct AuthResponse: Codable {
    var token: String
    var email: String
    var role: String?
}

struct APIErrorBody: Codable {
    var error: String?
}

struct SyncUIState {
    var syncing: Bool = false
    var error: String? = nil
    var lastSyncAt: Int64? = nil
}

/// 与 src/store.ts 的 LIST_COLORS 一致。
let listColors = [
    "#2564cf", "#0f7b8a", "#498205", "#986f0b",
    "#ca5010", "#8764b8", "#c239b3", "#a4262c",
]

func nextListColor(_ listCount: Int) -> String {
    listColors[listCount % listColors.count]
}

func pendingKey(_ entity: String, _ id: String) -> String {
    "\(entity):\(id)"
}

extension TodoList {
    var pendingKey: String { pendingKey("list", id) }
}

extension TodoTask {
    var pendingKey: String { pendingKey("task", id) }
}

extension Tombstone {
    var pendingKey: String { pendingKey(entity, id) }
}

/// 与 Web 端相同的修订号推进规则：新时间戳至少比旧值大 1。
func touchAt(_ previous: Int64, _ at: Int64) -> Int64 {
    max(at, previous + 1)
}

func nowMillis() -> Int64 {
    Int64(Date().timeIntervalSince1970 * 1000)
}

func newId(_ prefix: String) -> String {
    "\(prefix)_\(UUID().uuidString.lowercased())"
}
