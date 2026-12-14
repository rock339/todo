package com.todo.mobile.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 同步合并逻辑的 JVM 单测：不依赖 Android，只验证与 Go 服务端 seq/墓碑/LWW 契约配套的客户端行为。
 */
class SyncMergerTest {

    private val now = 1_700_000_000_000L

    private fun list(id: String, updatedAt: Long = 100, name: String = "工作") =
        TodoList(id = id, name = name, color = "#2564cf", createdAt = 10, updatedAt = updatedAt)

    private fun task(
        id: String,
        listId: String = "list_a",
        updatedAt: Long = 100,
        title: String = "写周报",
    ) = TodoTask(
        id = id,
        listId = listId,
        title = title,
        createdAt = 10,
        updatedAt = updatedAt,
    )

    @Test
    fun `collectChanges 把新增记录和墓碑分别放进 changes`() {
        val state = AppState(
            lists = listOf(list("list_a")),
            tasks = listOf(task("task_alive")),
            tombstones = listOf(Tombstone("task", "task_deleted", 200)),
            pending = mapOf(
                "list:list_a" to 1,
                "task:task_alive" to 1,
                "task:task_deleted" to 1,
            ),
            changeSeq = 1,
        )

        val (changes, snapshot) = SyncMerger.collectChanges(state)

        assertEquals(1, changes.lists.size)
        assertEquals("list_a", changes.lists.first().id)
        assertEquals(1, changes.tasks.size)
        assertEquals("task_alive", changes.tasks.first().id)
        assertEquals(1, changes.tombstones.size)
        assertEquals(listOf("task:task_deleted"), changes.tombstones.map { it.pendingKey() })
        assertEquals(3, snapshot.size)
    }

    @Test
    fun `merge 应用远端增量并清除已确认的 pending`() {
        val state = AppState(
            lists = listOf(list("list_a")),
            tasks = listOf(task("task_local")),
            pending = mapOf("list:list_a" to 3),
            changeSeq = 3,
            cursor = 5,
        )
        val response = SyncResponse(
            cursor = 9,
            lists = listOf(list("list_b", name = "远端清单")),
            tasks = listOf(task("task_remote", listId = "list_b")),
            tombstones = emptyList(),
        )

        val merged = SyncMerger.merge(state, response, listOf(SyncMerger.SnapshotEntry("list:list_a", 3)), now)

        assertEquals(9, merged.cursor)
        assertEquals(now, merged.lastSyncAt)
        assertTrue(merged.lists.any { it.id == "list_b" })
        assertTrue(merged.tasks.any { it.id == "task_remote" })
        assertTrue(merged.pending.isEmpty())
    }

    @Test
    fun `merge 保护请求发出后被本地再次修改的实体`() {
        val localTitle = "本地新标题"
        val state = AppState(
            lists = listOf(list("list_a")),
            tasks = listOf(task("task_1", title = localTitle, updatedAt = 500)),
            pending = mapOf("task:task_1" to 7),
            changeSeq = 7,
        )
        // 请求发出时 pending 修订号是 5，回包期间用户又改了一次，变成 7。
        val response = SyncResponse(
            cursor = 12,
            tasks = listOf(task("task_1", title = "远端旧标题", updatedAt = 300)),
        )

        val merged = SyncMerger.merge(state, response, listOf(SyncMerger.SnapshotEntry("task:task_1", 5)), now)

        assertEquals(localTitle, merged.tasks.first { it.id == "task_1" }.title)
        assertEquals(7L, merged.pending["task:task_1"])
    }

    @Test
    fun `merge 应用墓碑时级联删除清单下的任务`() {
        val state = AppState(
            lists = listOf(list("list_a")),
            tasks = listOf(task("task_1"), task("task_2")),
        )
        val response = SyncResponse(
            cursor = 20,
            tombstones = listOf(Tombstone("list", "list_a", 900)),
        )

        val merged = SyncMerger.merge(state, response, emptyList(), now)

        assertTrue(merged.lists.isEmpty())
        assertTrue(merged.tasks.isEmpty())
        assertEquals(1, merged.tombstones.size)
        assertEquals("list", merged.tombstones.first().entity)
    }

    @Test
    fun `merge 丢弃没有父清单的孤儿任务并补墓碑`() {
        val state = AppState(
            lists = emptyList(),
            tasks = listOf(task("task_orphan", listId = "list_missing", updatedAt = 400)),
        )
        val response = SyncResponse(cursor = 30)

        val merged = SyncMerger.merge(state, response, emptyList(), now)

        assertTrue(merged.tasks.isEmpty())
        val tombstone = merged.tombstones.firstOrNull { it.id == "task_orphan" }
        assertEquals("task", tombstone?.entity)
        // 墓碑时间取 max(now, 原 updatedAt + 1)，确保删除晚于本地记录。
        assertEquals(now, tombstone?.deletedAt)
        assertNull(merged.tasks.firstOrNull { it.id == "task_orphan" })
    }
}
