import Foundation

/// 同步合并逻辑（纯函数，不依赖 UIKit/URLSession，便于 XCTest）。
enum SyncMerger {

    struct SnapshotEntry: Equatable {
        let key: String
        let revision: Int64
    }

    /// 收集待同步变更：本地存在的记录按实体上传，本地已删除的记录改为提交墓碑。
    static func collectChanges(_ state: AppState) -> (changes: SyncChanges, snapshot: [SnapshotEntry]) {
        var lists: [String: TodoList] = [:]
        var tasks: [String: TodoTask] = [:]
        var tombstones: [String: Tombstone] = [:]
        var snapshot: [SnapshotEntry] = []

        for key in state.pending.keys.sorted() {
            guard let revision = state.pending[key] else { continue }
            snapshot.append(SnapshotEntry(key: key, revision: revision))

            let parts = key.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false)
            guard parts.count == 2 else { continue }
            let entity = String(parts[0])
            let id = String(parts[1])

            switch entity {
            case "list":
                if let list = state.lists.first(where: { $0.id == id }) {
                    lists[id] = list
                } else if let tombstone = state.tombstones.first(where: { $0.entity == "list" && $0.id == id }) {
                    tombstones[key] = tombstone
                }
            case "task":
                if let task = state.tasks.first(where: { $0.id == id }) {
                    tasks[id] = task
                } else if let tombstone = state.tombstones.first(where: { $0.entity == "task" && $0.id == id }) {
                    tombstones[key] = tombstone
                }
            default:
                continue
            }
        }

        return (
            SyncChanges(
                lists: lists.values.sorted { $0.createdAt < $1.createdAt },
                tasks: tasks.values.sorted { $0.createdAt < $1.createdAt },
                tombstones: tombstones.values.sorted { $0.deletedAt < $1.deletedAt }
            ),
            snapshot
        )
    }

    /// 合并远端增量，规则与 Android/Kotlin 端及 Web 端 sync reducer 一致。
    static func merge(
        state: AppState,
        response: SyncResponse,
        snapshot: [SnapshotEntry],
        now: Int64
    ) -> AppState {
        var pending = state.pending
        var protectedKeys = Set<String>()

        for entry in snapshot {
            if pending[entry.key] == entry.revision {
                pending.removeValue(forKey: entry.key)
            } else if pending[entry.key] != nil {
                protectedKeys.insert(entry.key)
            }
        }
        protectedKeys.formUnion(pending.keys)

        var lists = Dictionary(uniqueKeysWithValues: state.lists.map { ($0.id, $0) })
        var tasks = Dictionary(uniqueKeysWithValues: state.tasks.map { ($0.id, $0) })
        var tombstones = Dictionary(uniqueKeysWithValues: state.tombstones.map { ($0.pendingKey, $0) })

        for list in response.lists {
            if protectedKeys.contains(list.pendingKey) { continue }
            lists[list.id] = list
            tombstones.removeValue(forKey: list.pendingKey)
        }
        for task in response.tasks {
            if protectedKeys.contains(task.pendingKey) { continue }
            tasks[task.id] = task
            tombstones.removeValue(forKey: task.pendingKey)
        }
        for tombstone in response.tombstones {
            if protectedKeys.contains(tombstone.pendingKey) { continue }
            tombstones[tombstone.pendingKey] = tombstone
            if tombstone.entity == "list" {
                lists.removeValue(forKey: tombstone.id)
                tasks = tasks.filter { $0.value.listId != tombstone.id }
            } else {
                tasks.removeValue(forKey: tombstone.id)
            }
        }

        for (id, task) in Array(tasks) where lists[task.listId] == nil {
            tasks.removeValue(forKey: id)
            if !protectedKeys.contains(task.pendingKey) {
                tombstones[task.pendingKey] = Tombstone(
                    entity: "task",
                    id: id,
                    deletedAt: touchAt(task.updatedAt, now)
                )
            }
        }

        // pending 中已不存在的实体不再保留，避免队列无限增长。
        let existingKeys = Set(
            lists.keys.map { pendingKey("list", $0) }
                + tasks.keys.map { pendingKey("task", $0) }
                + tombstones.keys
        )
        pending = pending.filter { existingKeys.contains($0.key) }

        var next = state
        next.lists = lists.values.sorted { $0.createdAt < $1.createdAt }
        next.tasks = tasks.values.sorted { $0.createdAt < $1.createdAt }
        next.tombstones = tombstones.values.sorted { $0.deletedAt < $1.deletedAt }
        next.pending = pending
        next.cursor = response.cursor
        next.lastSyncAt = now
        return next
    }
}
