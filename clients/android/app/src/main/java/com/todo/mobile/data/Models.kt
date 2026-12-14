package com.todo.mobile.data

import kotlinx.serialization.Serializable

/**
 * 与 server/store.go 的 List/Task/Tombstone 一一对应的 JSON 结构。
 * 字段名必须与 Go 的 json tag 完全一致，服务端不接受额外字段以外的差异。
 */
@Serializable
data class TodoList(
    val id: String,
    val name: String,
    val color: String = "",
    val createdAt: Long,
    val updatedAt: Long,
)

/**
 * 重复规则：{kind:'daily'|'weekdays'|'weekly'|'monthly'|'yearly'}
 * 或 {kind:'custom', interval:1..999, unit:'day'|'week'|'month'|'year'}。
 * 服务端只校验它是合法 JSON 对象，客户端按 kind 解释未知规则时保持原样回传。
 */
@Serializable
data class Recurrence(
    val kind: String,
    val interval: Int? = null,
    val unit: String? = null,
    /** 按月/按年推进时固化的"日"，避免 1/31→2/28→3/28 的月末漂移。 */
    val anchorDay: Int? = null,
)

@Serializable
data class TodoTask(
    val id: String,
    val listId: String,
    val title: String,
    val completed: Boolean = false,
    val createdAt: Long,
    val updatedAt: Long,
    val completedAt: Long? = null,
    val important: Boolean = false,
    val dueDate: String? = null,
    val myDayDate: String? = null,
    val reminderAt: Long? = null,
    val recurrence: Recurrence? = null,
)

@Serializable
data class Tombstone(
    val entity: String,
    val id: String,
    val deletedAt: Long,
)

fun pendingKey(entity: String, id: String): String = "$entity:$id"

fun TodoList.pendingKey(): String = pendingKey("list", id)

fun TodoTask.pendingKey(): String = pendingKey("task", id)

fun Tombstone.pendingKey(): String = pendingKey(entity, id)

@Serializable
data class Session(
    val token: String,
    val email: String,
    val role: String = "user",
)

/** 本地持久化的完整状态，落在 filesDir/todo-state.json。 */
@Serializable
data class AppState(
    val lists: List<TodoList> = emptyList(),
    val tasks: List<TodoTask> = emptyList(),
    val tombstones: List<Tombstone> = emptyList(),
    val pending: Map<String, Long> = emptyMap(),
    val changeSeq: Long = 0,
    val cursor: Long = 0,
    val session: Session? = null,
    val offlineMode: Boolean = false,
    val lastSyncAt: Long? = null,
) {
    companion object {
        val EMPTY = AppState()
    }
}

// ---- 同步请求/响应 ----

@Serializable
data class SyncChanges(
    val lists: List<TodoList> = emptyList(),
    val tasks: List<TodoTask> = emptyList(),
    val tombstones: List<Tombstone> = emptyList(),
)

@Serializable
data class SyncRequest(
    val cursor: Long,
    val batchId: String,
    val changes: SyncChanges,
)

@Serializable
data class SyncResponse(
    val cursor: Long = 0,
    val lists: List<TodoList> = emptyList(),
    val tasks: List<TodoTask> = emptyList(),
    val tombstones: List<Tombstone> = emptyList(),
)

// ---- 鉴权 ----

@Serializable
data class AuthRequest(val email: String, val password: String)

@Serializable
data class AuthResponse(val token: String, val email: String, val role: String = "user")

@Serializable
data class ApiErrorBody(val error: String? = null)

/** 与 src/store.ts 的 LIST_COLORS 保持一致。 */
val LIST_COLORS = listOf(
    "#2564cf",
    "#0f7b8a",
    "#498205",
    "#986f0b",
    "#ca5010",
    "#8764b8",
    "#c239b3",
    "#a4262c",
)

fun nextListColor(listCount: Int): String = LIST_COLORS[listCount % LIST_COLORS.size]

/** 与 web 相同的修订号推进规则：新时间戳至少比旧值大 1。 */
fun touchAt(previous: Long, at: Long): Long = maxOf(at, previous + 1)

fun newId(prefix: String): String = "${prefix}_${java.util.UUID.randomUUID()}"
