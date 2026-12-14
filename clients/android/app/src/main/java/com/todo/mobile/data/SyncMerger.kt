package com.todo.mobile.data

/**
 * 同步合并逻辑（纯 Kotlin，无 Android 依赖，便于单元测试）。
 *
 * 与服务端语义配合：
 * - 请求携带待同步队列（pending）里的最新记录；本地已删除的实体改为提交墓碑。
 * - 响应是 seq > cursor 的增量，包含本批刚写入的记录。
 * - 合并时要保护请求发出后又被本地修改的实体，避免远端回包覆盖新编辑。
 */
object SyncMerger {

    data class SnapshotEntry(val key: String, val revision: Long)

    /** 收集待同步变更，并返回用于确认的修订号快照。 */
    fun collectChanges(state: AppState): Pair<SyncChanges, List<SnapshotEntry>> {
        val lists = LinkedHashMap<String, TodoList>()
        val tasks = LinkedHashMap<String, TodoTask>()
        val tombstones = LinkedHashMap<String, Tombstone>()
        val snapshot = ArrayList<SnapshotEntry>(state.pending.size)

        for ((key, revision) in state.pending) {
            snapshot.add(SnapshotEntry(key, revision))
            val separator = key.indexOf(':')
            if (separator <= 0) continue
            val entity = key.substring(0, separator)
            val id = key.substring(separator + 1)
            when (entity) {
                "list" -> {
                    val list = state.lists.firstOrNull { it.id == id }
                    if (list != null) {
                        lists[id] = list
                    } else {
                        state.tombstones.firstOrNull { it.entity == "list" && it.id == id }
                            ?.let { tombstones[key] = it }
                    }
                }
                "task" -> {
                    val task = state.tasks.firstOrNull { it.id == id }
                    if (task != null) {
                        tasks[id] = task
                    } else {
                        state.tombstones.firstOrNull { it.entity == "task" && it.id == id }
                            ?.let { tombstones[key] = it }
                    }
                }
            }
        }

        return Pair(
            SyncChanges(
                lists = lists.values.toList(),
                tasks = tasks.values.toList(),
                tombstones = tombstones.values.toList(),
            ),
            snapshot,
        )
    }

    /**
     * 合并远端增量：
     * 1. 从 pending 中移除“请求期间未被再次修改”的项；
     * 2. 仍处于 pending 的实体保持本地版本，不被远端覆盖；
     * 3. 墓碑删除本地实体，清单墓碑同时清掉该清单下的任务；
     * 4. 丢弃没有父清单的孤儿任务（服务端也不会接收这种任务）。
     */
    fun merge(
        state: AppState,
        response: SyncResponse,
        snapshot: List<SnapshotEntry>,
        now: Long,
    ): AppState {
        val pending = state.pending.toMutableMap()
        val protectedKeys = HashSet<String>()

        for (entry in snapshot) {
            if (pending[entry.key] == entry.revision) {
                pending.remove(entry.key)
            } else if (pending[entry.key] != null) {
                protectedKeys.add(entry.key)
            }
        }
        protectedKeys.addAll(pending.keys)

        val lists = LinkedHashMap<String, TodoList>().apply {
            state.lists.forEach { put(it.id, it) }
        }
        val tasks = LinkedHashMap<String, TodoTask>().apply {
            state.tasks.forEach { put(it.id, it) }
        }
        val tombstones = LinkedHashMap<String, Tombstone>().apply {
            state.tombstones.forEach { put(it.pendingKey(), it) }
        }

        for (list in response.lists) {
            val key = list.pendingKey()
            if (key in protectedKeys) continue
            lists[list.id] = list
            tombstones.remove(key)
        }
        for (task in response.tasks) {
            val key = task.pendingKey()
            if (key in protectedKeys) continue
            tasks[task.id] = task
            tombstones.remove(key)
        }
        for (tombstone in response.tombstones) {
            val key = tombstone.pendingKey()
            if (key in protectedKeys) continue
            tombstones[key] = tombstone
            if (tombstone.entity == "list") {
                lists.remove(tombstone.id)
                tasks.entries.removeAll { it.value.listId == tombstone.id }
            } else {
                tasks.remove(tombstone.id)
            }
        }

        val listIds = lists.keys
        val iterator = tasks.entries.iterator()
        while (iterator.hasNext()) {
            val (id, task) = iterator.next()
            if (task.listId !in listIds) {
                iterator.remove()
                val key = task.pendingKey()
                if (key !in protectedKeys) {
                    tombstones[key] = Tombstone("task", id, touchAt(task.updatedAt, now))
                }
            }
        }

        // 已不存在于任何集合中的待同步键不再保留，避免 pending 无限增长。
        val existingKeys = HashSet<String>()
        lists.keys.forEach { existingKeys.add(pendingKey("list", it)) }
        tasks.keys.forEach { existingKeys.add(pendingKey("task", it)) }
        tombstones.keys.forEach { existingKeys.add(it) }
        pending.keys.retainAll(existingKeys)

        return state.copy(
            lists = lists.values.toList(),
            tasks = tasks.values.toList(),
            tombstones = tombstones.values.toList(),
            pending = pending,
            cursor = response.cursor,
            lastSyncAt = now,
        )
    }
}
