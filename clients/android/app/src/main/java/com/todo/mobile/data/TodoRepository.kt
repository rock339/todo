package com.todo.mobile.data

import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import java.util.UUID

data class SyncUiState(
    val syncing: Boolean = false,
    val error: String? = null,
    val lastSyncAt: Long? = null,
)

data class AuthResult(val ok: Boolean, val message: String? = null)

/**
 * 单一数据源：所有界面读写 [state]，所有变更先落本地再排队同步。
 * 同步失败不回滚本地修改，pending 队列会在下次成功同步后清空。
 */
class TodoRepository(context: Context) {

    private val store = LocalStore(context.applicationContext)
    private val api = ApiClient()
    private val network = NetworkMonitor(context.applicationContext)

    private val _state = MutableStateFlow(store.load())
    val state: StateFlow<AppState> = _state.asStateFlow()

    private val _sync = MutableStateFlow(
        SyncUiState(
            lastSyncAt = _state.value.lastSyncAt,
            // 本地存档损坏时给出可操作提示，而不是静默从空白数据继续。
            error = store.lastCorruptionBackup?.let {
                "本地数据损坏，已备份为 $it，当前以空白数据启动"
            },
        ),
    )
    val sync: StateFlow<SyncUiState> = _sync.asStateFlow()

    val online: StateFlow<Boolean> = network.online

    private val persistMutex = Mutex()
    private val syncMutex = Mutex()

    suspend fun initialize() {
        clearStaleMyDay(todayKey())
        if (_state.value.session != null) syncNow()
    }

    // ---- 清单 ----

    suspend fun addList(name: String): String? {
        val trimmed = name.trim()
        if (trimmed.isEmpty()) return null
        val now = System.currentTimeMillis()
        val list = TodoList(
            id = newId("list"),
            name = trimmed,
            color = nextListColor(_state.value.lists.size),
            createdAt = now,
            updatedAt = now,
        )
        mutate { current ->
            current.copy(lists = current.lists + list).enqueue(listOf(list.pendingKey()))
        }
        return list.id
    }

    suspend fun renameList(id: String, name: String) {
        val trimmed = name.trim()
        val list = _state.value.lists.firstOrNull { it.id == id } ?: return
        if (trimmed.isEmpty() || trimmed == list.name) return
        val updated = list.copy(name = trimmed, updatedAt = touchAt(list.updatedAt, System.currentTimeMillis()))
        mutate { current ->
            current.copy(lists = current.lists.map { if (it.id == id) updated else it })
                .enqueue(listOf(updated.pendingKey()))
        }
    }

    suspend fun deleteList(id: String) {
        val current = _state.value
        val list = current.lists.firstOrNull { it.id == id } ?: return
        val now = System.currentTimeMillis()
        val removedTasks = current.tasks.filter { it.listId == id }
        var tombstones = current.tombstones.upsert(
            Tombstone("list", id, touchAt(list.updatedAt, now)),
        )
        for (task in removedTasks) {
            tombstones = tombstones.upsert(Tombstone("task", task.id, touchAt(task.updatedAt, now)))
        }
        val keys = listOf(list.pendingKey()) + removedTasks.map { it.pendingKey() }
        mutate { state ->
            state.copy(
                lists = state.lists.filterNot { it.id == id },
                tasks = state.tasks.filterNot { it.listId == id },
                tombstones = tombstones,
            ).enqueue(keys)
        }
    }

    // ---- 任务 ----

    suspend fun addTask(listId: String, title: String) {
        val trimmed = title.trim()
        if (trimmed.isEmpty()) return
        if (_state.value.lists.none { it.id == listId }) return
        val now = System.currentTimeMillis()
        val task = TodoTask(
            id = newId("task"),
            listId = listId,
            title = trimmed,
            createdAt = now,
            updatedAt = now,
        )
        mutate { current ->
            current.copy(tasks = current.tasks + task).enqueue(listOf(task.pendingKey()))
        }
    }

    /**
     * 完成/取消完成。重复任务完成时按 src/store.ts 的规则：
     * 原任务推进到下一次日期并保留规则，同时生成一条已完成实例。
     */
    suspend fun toggleTask(id: String) {
        val now = System.currentTimeMillis()
        val task = _state.value.tasks.firstOrNull { it.id == id } ?: return

        if (task.completed) {
            val updated = task.copy(completed = false, completedAt = null, updatedAt = touchAt(task.updatedAt, now))
            applyTaskUpdate(updated)
            return
        }

        val rule = RecurrenceRules.normalize(task.recurrence)
        if (rule == null) {
            applyTaskUpdate(task.copy(completed = true, completedAt = now, updatedAt = touchAt(task.updatedAt, now)))
            return
        }

        val baseDue = task.dueDate ?: todayKey()
        // 固化锚点日：1/31 完成后应回到 3/31，而不是从 2/28 一路漂移。
        val anchoredRule = RecurrenceRules.withAnchor(rule, baseDue) ?: rule
        val nextDue = RecurrenceRules.nextOccurrenceDate(baseDue, anchoredRule)
        val nextReminder = task.reminderAt?.let { shiftReminderToDate(it, nextDue) }
        val next = task.copy(
            completed = false,
            completedAt = null,
            dueDate = nextDue,
            reminderAt = nextReminder,
            recurrence = anchoredRule,
            updatedAt = touchAt(task.updatedAt, now),
        )
        val instance = task.copy(
            id = newId("task"),
            completed = true,
            completedAt = now,
            updatedAt = now,
            recurrence = null,
        )
        mutate { current ->
            current.copy(
                tasks = current.tasks.map { if (it.id == id) next else it } + instance,
            ).enqueue(listOf(next.pendingKey(), instance.pendingKey()))
        }
    }

    suspend fun deleteTask(id: String) {
        val task = _state.value.tasks.firstOrNull { it.id == id } ?: return
        val tombstone = Tombstone("task", id, touchAt(task.updatedAt, System.currentTimeMillis()))
        mutate { current ->
            current.copy(
                tasks = current.tasks.filterNot { it.id == id },
                tombstones = current.tombstones.upsert(tombstone),
            ).enqueue(listOf(task.pendingKey()))
        }
    }

    suspend fun setTitle(id: String, title: String) {
        val trimmed = title.trim()
        if (trimmed.isEmpty()) return
        val task = _state.value.tasks.firstOrNull { it.id == id } ?: return
        if (trimmed == task.title) return
        applyTaskUpdate(task.copy(title = trimmed, updatedAt = touchAt(task.updatedAt, System.currentTimeMillis())))
    }

    suspend fun setImportant(id: String, important: Boolean) =
        updateTask(id) { it.copy(important = important) }

    suspend fun setDueDate(id: String, dueDate: String?) =
        updateTask(id) { it.copy(dueDate = dueDate?.takeIf { key -> isDateKey(key) }) }

    suspend fun setReminder(id: String, reminderAt: Long?) =
        updateTask(id) { it.copy(reminderAt = reminderAt) }

    suspend fun setRecurrence(id: String, option: String) =
        updateTask(id) { it.copy(recurrence = RecurrenceRules.ruleOf(option)) }

    suspend fun toggleMyDay(id: String, date: String = todayKey()) =
        updateTask(id) { it.copy(myDayDate = if (it.myDayDate == date) null else date) }

    /** 「我的一天」按设备本地日期切换：跨天后清理旧标记。 */
    suspend fun clearStaleMyDay(today: String = todayKey()) {
        val stale = _state.value.tasks.filter { it.myDayDate != null && it.myDayDate < today }
        if (stale.isEmpty()) return
        val now = System.currentTimeMillis()
        val staleIds = stale.map { it.id }.toSet()
        mutate { current ->
            current.copy(
                tasks = current.tasks.map {
                    if (it.id in staleIds) it.copy(myDayDate = null, updatedAt = touchAt(it.updatedAt, now)) else it
                },
            ).enqueue(stale.map { it.pendingKey() })
        }
    }

    private suspend fun updateTask(id: String, transform: (TodoTask) -> TodoTask) {
        val task = _state.value.tasks.firstOrNull { it.id == id } ?: return
        val candidate = transform(task)
        applyTaskUpdate(candidate.copy(updatedAt = touchAt(task.updatedAt, System.currentTimeMillis())))
    }

    private suspend fun applyTaskUpdate(updated: TodoTask) {
        mutate { current ->
            current.copy(tasks = current.tasks.map { if (it.id == updated.id) updated else it })
                .enqueue(listOf(updated.pendingKey()))
        }
    }

    // ---- 鉴权 ----

    suspend fun login(email: String, password: String): AuthResult = authenticate(email, password, register = false)

    suspend fun register(email: String, password: String): AuthResult = authenticate(email, password, register = true)

    private suspend fun authenticate(email: String, password: String, register: Boolean): AuthResult {
        val trimmedEmail = email.trim()
        if (trimmedEmail.isEmpty() || password.isEmpty()) {
            return AuthResult(false, "请填写邮箱与密码")
        }
        return try {
            val session = if (register) api.register(trimmedEmail, password) else api.login(trimmedEmail, password)
            mutate { it.copy(session = session, cursor = 0, offlineMode = false, lastSyncAt = null) }
            _sync.update { it.copy(error = null) }
            AuthResult(true)
        } catch (e: ApiException) {
            AuthResult(false, authMessage(e, register))
        }
    }

    private fun authMessage(error: ApiException, register: Boolean): String = when {
        error.status == 401 -> "邮箱或密码不正确"
        error.status == 409 -> "该邮箱已注册，请直接登录"
        error.status == 400 -> error.message
        error.status == 0 -> error.message
        else -> if (register) "注册失败，请稍后重试" else "登录失败，请稍后重试"
    }

    suspend fun logout() {
        val token = _state.value.session?.token
        if (token != null) {
            runCatching { api.logout(token) }
        }
        mutate { it.copy(session = null, cursor = 0, offlineMode = false, lastSyncAt = null) }
        _sync.update { SyncUiState() }
    }

    // ---- 账户与安全 ----

    suspend fun loadSessions(): Result<List<SessionInfo>> {
        val session = _state.value.session
            ?: return Result.failure(ApiException(401, "未登录"))
        return runCatching { api.listSessions(session.token) }
    }

    suspend fun revokeSession(sessionId: String): AuthResult {
        val session = _state.value.session
            ?: return AuthResult(false, "未登录")
        return try {
            api.revokeSession(session.token, sessionId)
            AuthResult(true, "该设备已退出登录")
        } catch (e: ApiException) {
            AuthResult(false, e.message)
        }
    }

    suspend fun revokeOtherSessions(): AuthResult {
        val session = _state.value.session
            ?: return AuthResult(false, "未登录")
        return try {
            val revoked = api.revokeOtherSessions(session.token)
            AuthResult(true, "已退出 $revoked 个其他设备")
        } catch (e: ApiException) {
            AuthResult(false, e.message)
        }
    }

    suspend fun changePassword(currentPassword: String, newPassword: String): AuthResult {
        val session = _state.value.session
            ?: return AuthResult(false, "未登录")
        if (newPassword.length < 8) return AuthResult(false, "新密码至少 8 位")
        return try {
            val revoked = api.changePassword(session.token, currentPassword, newPassword)
            AuthResult(true, "密码已更新，其他 $revoked 个设备已退出")
        } catch (e: ApiException) {
            AuthResult(false, e.message)
        }
    }

    /** 不登录也能完整使用本地功能，与 Web 端一致。 */
    suspend fun continueOffline() {
        mutate { it.copy(offlineMode = true) }
    }

    /** 从离线模式回到登录页。 */
    suspend fun requestLogin() {
        mutate { it.copy(offlineMode = false) }
    }

    // ---- 同步 ----

    suspend fun syncNow() {
        val snapshotState = _state.value
        val session = snapshotState.session ?: return
        if (!network.isOnline()) {
            _sync.update { it.copy(error = "当前离线，修改已保存在本地") }
            return
        }

        syncMutex.withLock {
            if (_sync.value.syncing) return
            _sync.update { it.copy(syncing = true, error = null) }
            try {
                val (changes, snapshot) = SyncMerger.collectChanges(snapshotState)
                val response = api.sync(
                    token = session.token,
                    cursor = snapshotState.cursor,
                    batchId = UUID.randomUUID().toString(),
                    changes = changes,
                )
                val merged = SyncMerger.merge(_state.value, response, snapshot, System.currentTimeMillis())
                _state.value = merged
                persist(merged)
                _sync.update { it.copy(syncing = false, error = null, lastSyncAt = merged.lastSyncAt) }
            } catch (e: ApiException) {
                if (e.status == 401) {
                    val cleared = _state.updateAndGet { it.copy(session = null, cursor = 0) }
                    persist(cleared)
                    _sync.update { it.copy(syncing = false, error = "登录已过期，请重新登录") }
                } else {
                    _sync.update { it.copy(syncing = false, error = e.message) }
                }
            } catch (e: Exception) {
                _sync.update { it.copy(syncing = false, error = e.message ?: "同步失败") }
            }
        }
    }

    // ---- 内部 ----

    private suspend fun mutate(block: (AppState) -> AppState) {
        val next = _state.updateAndGet(block)
        persist(next)
    }

    private suspend fun persist(state: AppState) {
        withContext(Dispatchers.IO) {
            persistMutex.withLock { store.save(state) }
        }
    }

    private fun AppState.enqueue(keys: Collection<String>): AppState {
        if (keys.isEmpty()) return this
        val revision = changeSeq + 1
        val next = pending.toMutableMap()
        keys.forEach { next[it] = revision }
        return copy(pending = next, changeSeq = revision)
    }

    private fun List<Tombstone>.upsert(tombstone: Tombstone): List<Tombstone> =
        filterNot { it.entity == tombstone.entity && it.id == tombstone.id } + tombstone

    private fun shiftReminderToDate(timestamp: Long, dateKey: String): Long? {
        val date = parseDateKey(dateKey) ?: return null
        val time = Instant.ofEpochMilli(timestamp).atZone(ZoneId.systemDefault()).toLocalTime()
        return date.atTime(time.hour, time.minute).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()
    }
}
