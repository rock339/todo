import Foundation

/// 智能清单，与 src/smart.ts 的三个入口一致。
enum SmartList: String, CaseIterable, Identifiable {
    case myDay = "myday"
    case important = "important"
    case planned = "planned"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .myDay: return "我的一天"
        case .important: return "重要"
        case .planned: return "计划内"
        }
    }

    var symbol: String {
        switch self {
        case .myDay: return "sun.max"
        case .important: return "star"
        case .planned: return "calendar"
        }
    }
}

enum SyncPhase {
    case signedOut
    case syncing
    case error
    case pending
    case synced

    var label: String {
        switch self {
        case .signedOut: return "未登录"
        case .syncing: return "同步中"
        case .error: return "同步失败"
        case .pending: return "待同步"
        case .synced: return "已同步"
        }
    }
}

/// 单一数据源：本地优先写入，pending 队列负责补传；所有同步逻辑通过 SyncMerger 保证幂等合并。
@MainActor
final class AppStore: ObservableObject {

    @Published private(set) var state: AppState
    @Published private(set) var syncState: SyncUIState
    @Published private(set) var authBusy = false
    @Published private(set) var authError: String?
    @Published private(set) var sessions: [SessionInfo] = []
    @Published private(set) var accountBusy = false
    @Published private(set) var accountMessage: String?
    @Published private(set) var accountError: String?

    private let api: TodoAPIClient
    private let persistence: StatePersistence
    private var syncing = false
    private var pendingSyncTask: Task<Void, Never>?

    init(
        api: TodoAPIClient = URLSessionAPIClient(),
        persistence: StatePersistence = FileStatePersistence()
    ) {
        self.api = api
        self.persistence = persistence
        let loaded = persistence.load()
        self.state = loaded
        var initialSync = SyncUIState(lastSyncAt: loaded.lastSyncAt)
        if let backup = persistence.lastCorruptionBackup {
            // 本地存档损坏时给出可操作提示，而不是静默从空白数据继续。
            initialSync.error = "本地数据损坏，已备份为 \(backup)，当前以空白数据启动"
        }
        self.syncState = initialSync
    }

    var syncPhase: SyncPhase {
        if state.session == nil { return .signedOut }
        if syncState.syncing { return .syncing }
        if syncState.error != nil { return .error }
        if !state.pending.isEmpty { return .pending }
        return .synced
    }

    // MARK: - 鉴权

    @discardableResult
    func login(email: String, password: String) async -> Bool {
        await authenticate(email: email, password: password, register: false)
    }

    @discardableResult
    func register(email: String, password: String) async -> Bool {
        await authenticate(email: email, password: password, register: true)
    }

    private func authenticate(email: String, password: String, register: Bool) async -> Bool {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !password.isEmpty else {
            authError = "请填写邮箱与密码"
            return false
        }
        guard !authBusy else { return false }

        authBusy = true
        authError = nil
        defer { authBusy = false }

        do {
            let session = register
                ? try await api.register(email: trimmed, password: password)
                : try await api.login(email: trimmed, password: password)
            mutate { state in
                state.session = session
                state.cursor = 0
                state.offlineMode = false
                state.lastSyncAt = nil
            }
            syncState.error = nil
            return true
        } catch let error as APIError {
            authError = Self.authMessage(error, register: register)
            return false
        } catch {
            authError = register ? "注册失败，请稍后重试" : "登录失败，请稍后重试"
            return false
        }
    }

    private static func authMessage(_ error: APIError, register: Bool) -> String {
        switch error {
        case .unauthorized:
            return "邮箱或密码不正确"
        case .status(let code, let message):
            if code == 409 { return "该邮箱已注册，请直接登录" }
            if code == 400 { return message }
            return register ? "注册失败，请稍后重试" : "登录失败，请稍后重试"
        case .network:
            return error.message
        case .decoding:
            return "服务端响应格式不正确"
        }
    }

    func continueOffline() {
        mutate { $0.offlineMode = true }
    }

    func requestLogin() {
        mutate { $0.offlineMode = false }
    }

    func logout() async {
        if let token = state.session?.token {
            try? await api.logout(token: token)
        }
        mutate { state in
            state.session = nil
            state.cursor = 0
            state.offlineMode = false
            state.lastSyncAt = nil
        }
        syncState = SyncUIState()
        sessions = []
        accountMessage = nil
        accountError = nil
    }

    func clearAuthError() {
        authError = nil
    }

    // MARK: - 账户与安全

    func loadSessions() async {
        guard let session = state.session, !accountBusy else { return }
        accountBusy = true
        accountError = nil
        defer { accountBusy = false }
        do {
            sessions = try await api.sessions(token: session.token)
        } catch {
            accountError = accountMessage(for: error)
        }
    }

    func revokeSession(id: String) async {
        guard let session = state.session, !accountBusy else { return }
        accountBusy = true
        accountMessage = nil
        accountError = nil
        defer { accountBusy = false }
        do {
            try await api.revokeSession(token: session.token, sessionID: id)
            accountMessage = "该设备已退出登录"
            sessions = try await api.sessions(token: session.token)
        } catch {
            accountError = accountMessage(for: error)
        }
    }

    func revokeOtherSessions() async {
        guard let session = state.session, !accountBusy else { return }
        accountBusy = true
        accountMessage = nil
        accountError = nil
        defer { accountBusy = false }
        do {
            let revoked = try await api.revokeOtherSessions(token: session.token)
            accountMessage = "已退出 \(revoked) 个其他设备"
            sessions = try await api.sessions(token: session.token)
        } catch {
            accountError = accountMessage(for: error)
        }
    }

    @discardableResult
    func changePassword(currentPassword: String, newPassword: String) async -> Bool {
        guard let session = state.session, !accountBusy else { return false }
        if newPassword.count < 8 {
            accountError = "新密码至少 8 位"
            return false
        }
        accountBusy = true
        accountMessage = nil
        accountError = nil
        defer { accountBusy = false }
        do {
            let revoked = try await api.changePassword(
                token: session.token,
                currentPassword: currentPassword,
                newPassword: newPassword
            )
            accountMessage = "密码已更新，其他 \(revoked) 个设备已退出"
            sessions = try await api.sessions(token: session.token)
            return true
        } catch {
            accountError = accountMessage(for: error)
            return false
        }
    }

    func clearAccountFeedback() {
        accountMessage = nil
        accountError = nil
    }

    private func accountMessage(for error: Error) -> String {
        (error as? APIError)?.message ?? "操作失败，请稍后重试"
    }

    // MARK: - 清单

    @discardableResult
    func addList(_ name: String) -> String? {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let timestamp = nowMillis()
        let list = TodoList(
            id: newId("list"),
            name: trimmed,
            color: nextListColor(state.lists.count),
            createdAt: timestamp,
            updatedAt: timestamp
        )
        mutate { state in
            state.lists.append(list)
            enqueue([list.pendingKey], in: &state)
        }
        return list.id
    }

    func renameList(id: String, name: String) {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let list = state.lists.first(where: { $0.id == id }),
              !trimmed.isEmpty,
              trimmed != list.name else { return }
        var updated = list
        updated.name = trimmed
        updated.updatedAt = touchAt(list.updatedAt, nowMillis())
        mutate { state in
            if let index = state.lists.firstIndex(where: { $0.id == id }) {
                state.lists[index] = updated
            }
            enqueue([updated.pendingKey], in: &state)
        }
    }

    func deleteList(id: String) {
        guard let list = state.lists.first(where: { $0.id == id }) else { return }
        let timestamp = nowMillis()
        let removedTasks = state.tasks.filter { $0.listId == id }
        var tombstones = state.tombstones.filter { !($0.entity == "list" && $0.id == id) }
        tombstones.append(Tombstone(entity: "list", id: id, deletedAt: touchAt(list.updatedAt, timestamp)))
        for task in removedTasks {
            tombstones.removeAll { $0.entity == "task" && $0.id == task.id }
            tombstones.append(Tombstone(entity: "task", id: task.id, deletedAt: touchAt(task.updatedAt, timestamp)))
        }
        let keys = [list.pendingKey] + removedTasks.map { $0.pendingKey }
        mutate { state in
            state.lists.removeAll { $0.id == id }
            state.tasks.removeAll { $0.listId == id }
            state.tombstones = tombstones
            enqueue(keys, in: &state)
        }
    }

    // MARK: - 任务

    func addTask(listId: String, title: String) {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, state.lists.contains(where: { $0.id == listId }) else { return }
        let timestamp = nowMillis()
        let task = TodoTask(
            id: newId("task"),
            listId: listId,
            title: trimmed,
            createdAt: timestamp,
            updatedAt: timestamp
        )
        mutate { state in
            state.tasks.append(task)
            enqueue([task.pendingKey], in: &state)
        }
    }

    /// 完成/取消完成；重复任务完成后原任务推进到下一次并生成已完成实例。
    func toggleTask(id: String) {
        guard let task = state.tasks.first(where: { $0.id == id }) else { return }
        let timestamp = nowMillis()

        if task.completed {
            var updated = task
            updated.completed = false
            updated.completedAt = nil
            updated.updatedAt = touchAt(task.updatedAt, timestamp)
            replaceTask(updated)
            return
        }

        guard let rule = RecurrenceRules.normalize(task.recurrence) else {
            var updated = task
            updated.completed = true
            updated.completedAt = timestamp
            updated.updatedAt = touchAt(task.updatedAt, timestamp)
            replaceTask(updated)
            return
        }

        let baseDue = task.dueDate ?? DateKeys.todayKey()
        // 固化锚点日：1/31 完成后应回到 3/31，而不是从 2/28 一路漂移。
        let anchored = RecurrenceRules.withAnchor(rule, dueDate: baseDue)
        let nextDue = RecurrenceRules.nextOccurrenceDate(baseDue, rule: anchored)
        var next = task
        next.completed = false
        next.completedAt = nil
        next.dueDate = nextDue
        next.recurrence = anchored
        next.updatedAt = touchAt(task.updatedAt, timestamp)
        if let reminder = task.reminderAt {
            next.reminderAt = DateKeys.shift(reminder, to: nextDue)
        }

        let instance = TodoTask(
            id: newId("task"),
            listId: task.listId,
            title: task.title,
            completed: true,
            createdAt: task.createdAt,
            updatedAt: timestamp,
            completedAt: timestamp,
            important: task.important,
            dueDate: task.dueDate,
            myDayDate: task.myDayDate,
            reminderAt: task.reminderAt,
            recurrence: nil
        )
        mutate { state in
            if let index = state.tasks.firstIndex(where: { $0.id == id }) {
                state.tasks[index] = next
            }
            state.tasks.append(instance)
            enqueue([next.pendingKey, instance.pendingKey], in: &state)
        }
    }

    func deleteTask(id: String) {
        guard let task = state.tasks.first(where: { $0.id == id }) else { return }
        let tombstone = Tombstone(entity: "task", id: id, deletedAt: touchAt(task.updatedAt, nowMillis()))
        mutate { state in
            state.tasks.removeAll { $0.id == id }
            state.tombstones.removeAll { $0.entity == "task" && $0.id == id }
            state.tombstones.append(tombstone)
            enqueue([task.pendingKey], in: &state)
        }
    }

    func setTitle(id: String, title: String) {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let task = state.tasks.first(where: { $0.id == id }), !trimmed.isEmpty, trimmed != task.title else { return }
        var updated = task
        updated.title = trimmed
        updated.updatedAt = touchAt(task.updatedAt, nowMillis())
        replaceTask(updated)
    }

    func setImportant(id: String, important: Bool) {
        updateTask(id) { $0.important = important }
    }

    func setDueDate(id: String, dueDate: String?) {
        updateTask(id) { $0.dueDate = DateKeys.isDateKey(dueDate) ? dueDate : nil }
    }

    func setReminder(id: String, reminderAt: Int64?) {
        updateTask(id) { $0.reminderAt = reminderAt }
    }

    func setRecurrence(id: String, option: String) {
        updateTask(id) { $0.recurrence = RecurrenceRules.rule(for: option) }
    }

    func toggleMyDay(id: String, date: String = DateKeys.todayKey()) {
        updateTask(id) { task in
            task.myDayDate = task.myDayDate == date ? nil : date
        }
    }

    /// 「我的一天」按设备本地日期切换：跨天后清理旧标记。
    func clearStaleMyDay(today: String = DateKeys.todayKey()) {
        let stale = state.tasks.filter { task in
            guard let date = task.myDayDate else { return false }
            return date < today
        }
        guard !stale.isEmpty else { return }
        let timestamp = nowMillis()
        let staleIds = Set(stale.map { $0.id })
        mutate { state in
            for index in state.tasks.indices where staleIds.contains(state.tasks[index].id) {
                state.tasks[index].myDayDate = nil
                state.tasks[index].updatedAt = touchAt(state.tasks[index].updatedAt, timestamp)
            }
            enqueue(stale.map { $0.pendingKey }, in: &state)
        }
    }

    // MARK: - 同步

    func syncNow() async {
        guard let session = state.session, !syncing else { return }
        syncing = true
        syncState.syncing = true
        syncState.error = nil
        defer {
            syncing = false
            syncState.syncing = false
        }

        let snapshotState = state
        let (changes, snapshot) = SyncMerger.collectChanges(snapshotState)

        do {
            let response = try await api.sync(
                token: session.token,
                cursor: snapshotState.cursor,
                batchId: UUID().uuidString,
                changes: changes
            )
            let merged = SyncMerger.merge(
                state: state,
                response: response,
                snapshot: snapshot,
                now: nowMillis()
            )
            state = merged
            persistence.save(merged)
            syncState.lastSyncAt = merged.lastSyncAt
            syncState.error = nil
        } catch let error as APIError {
            if case .unauthorized = error {
                mutate { state in
                    state.session = nil
                    state.cursor = 0
                }
                syncState.error = "登录已过期，请重新登录"
            } else {
                syncState.error = error.message
            }
        } catch {
            syncState.error = "同步失败"
        }
    }

    // MARK: - 查询

    func tasks(forList listId: String?, smart: SmartList?) -> [TodoTask] {
        let today = DateKeys.todayKey()
        let base: [TodoTask]
        switch (listId, smart) {
        case let (listId?, _):
            base = state.tasks.filter { $0.listId == listId }
        case let (nil, smart?):
            switch smart {
            case .myDay: base = state.tasks.filter { $0.myDayDate == today }
            case .important: base = state.tasks.filter { $0.important }
            case .planned: base = state.tasks.filter { $0.dueDate != nil }
            }
        default:
            base = []
        }
        return base.sorted { lhs, rhs in
            if lhs.completed != rhs.completed { return !lhs.completed }
            if (lhs.dueDate == nil) != (rhs.dueDate == nil) { return lhs.dueDate != nil }
            if let leftDue = lhs.dueDate, let rightDue = rhs.dueDate, leftDue != rightDue {
                return leftDue < rightDue
            }
            return lhs.createdAt > rhs.createdAt
        }
    }

    func incompleteCount(listId: String) -> Int {
        state.tasks.filter { $0.listId == listId && !$0.completed }.count
    }

    var myDayCount: Int {
        let today = DateKeys.todayKey()
        return state.tasks.filter { !$0.completed && $0.myDayDate == today }.count
    }

    var importantCount: Int {
        state.tasks.filter { !$0.completed && $0.important }.count
    }

    var plannedCount: Int {
        state.tasks.filter { !$0.completed && $0.dueDate != nil }.count
    }

    func listName(_ id: String) -> String? {
        state.lists.first(where: { $0.id == id })?.name
    }

    // MARK: - 内部

    private func replaceTask(_ updated: TodoTask) {
        mutate { state in
            if let index = state.tasks.firstIndex(where: { $0.id == updated.id }) {
                state.tasks[index] = updated
            }
            enqueue([updated.pendingKey], in: &state)
        }
    }

    private func updateTask(_ id: String, _ transform: (inout TodoTask) -> Void) {
        guard let task = state.tasks.first(where: { $0.id == id }) else { return }
        var updated = task
        transform(&updated)
        updated.updatedAt = touchAt(task.updatedAt, nowMillis())
        replaceTask(updated)
    }

    private func mutate(_ block: (inout AppState) -> Void) {
        var next = state
        block(&next)
        state = next
        persistence.save(next)
        scheduleSync()
    }

    /// 本地修改后做一次短防抖同步，避免连续编辑产生大量批次。
    private func scheduleSync() {
        guard state.session != nil else { return }
        pendingSyncTask?.cancel()
        pendingSyncTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 800_000_000)
            guard !Task.isCancelled else { return }
            await self?.syncNow()
        }
    }

    private func enqueue(_ keys: [String], in state: inout AppState) {
        guard !keys.isEmpty else { return }
        let revision = state.changeSeq + 1
        for key in keys {
            state.pending[key] = revision
        }
        state.changeSeq = revision
    }
}
