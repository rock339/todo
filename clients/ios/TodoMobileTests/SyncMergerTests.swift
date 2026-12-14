import XCTest
@testable import TodoMobile

/// 同步合并逻辑测试：与 Android JVM 单测使用同一组用例，保证三端行为一致。
final class SyncMergerTests: XCTestCase {

    private let now: Int64 = 1_700_000_000_000

    private func makeList(id: String, updatedAt: Int64 = 100, name: String = "工作") -> TodoList {
        TodoList(id: id, name: name, color: "#2564cf", createdAt: 10, updatedAt: updatedAt)
    }

    private func makeTask(
        id: String,
        listId: String = "list_a",
        updatedAt: Int64 = 100,
        title: String = "写周报"
    ) -> TodoTask {
        TodoTask(id: id, listId: listId, title: title, createdAt: 10, updatedAt: updatedAt)
    }

    func testCollectChangesSeparatesLiveRecordsAndTombstones() {
        let state = AppState(
            lists: [makeList(id: "list_a")],
            tasks: [makeTask(id: "task_alive")],
            tombstones: [Tombstone(entity: "task", id: "task_deleted", deletedAt: 200)],
            pending: [
                "list:list_a": 1,
                "task:task_alive": 1,
                "task:task_deleted": 1,
            ],
            changeSeq: 1
        )

        let (changes, snapshot) = SyncMerger.collectChanges(state)

        XCTAssertEqual(changes.lists.map(\.id), ["list_a"])
        XCTAssertEqual(changes.tasks.map(\.id), ["task_alive"])
        XCTAssertEqual(changes.tombstones.map(\.id), ["task_deleted"])
        XCTAssertEqual(snapshot.count, 3)
    }

    func testMergeAppliesRemoteDeltaAndClearsConfirmedPending() {
        let state = AppState(
            lists: [makeList(id: "list_a")],
            tasks: [makeTask(id: "task_local")],
            pending: ["list:list_a": 3],
            changeSeq: 3,
            cursor: 5
        )
        let response = SyncResponse(
            cursor: 9,
            lists: [makeList(id: "list_b", name: "远端清单")],
            tasks: [makeTask(id: "task_remote", listId: "list_b")],
            tombstones: []
        )

        let merged = SyncMerger.merge(
            state: state,
            response: response,
            snapshot: [SyncMerger.SnapshotEntry(key: "list:list_a", revision: 3)],
            now: now
        )

        XCTAssertEqual(merged.cursor, 9)
        XCTAssertEqual(merged.lastSyncAt, now)
        XCTAssertTrue(merged.lists.contains { $0.id == "list_b" })
        XCTAssertTrue(merged.tasks.contains { $0.id == "task_remote" })
        XCTAssertTrue(merged.pending.isEmpty)
    }

    func testMergeProtectsEntityEditedWhileRequestInFlight() {
        let state = AppState(
            lists: [makeList(id: "list_a")],
            tasks: [makeTask(id: "task_1", updatedAt: 500, title: "本地新标题")],
            pending: ["task:task_1": 7],
            changeSeq: 7
        )
        let response = SyncResponse(
            cursor: 12,
            tasks: [makeTask(id: "task_1", updatedAt: 300, title: "远端旧标题")]
        )

        let merged = SyncMerger.merge(
            state: state,
            response: response,
            snapshot: [SyncMerger.SnapshotEntry(key: "task:task_1", revision: 5)],
            now: now
        )

        XCTAssertEqual(merged.tasks.first { $0.id == "task_1" }?.title, "本地新标题")
        XCTAssertEqual(merged.pending["task:task_1"], 7)
    }

    func testMergeTombstoneCascadesListTasks() {
        let state = AppState(
            lists: [makeList(id: "list_a")],
            tasks: [makeTask(id: "task_1"), makeTask(id: "task_2")]
        )
        let response = SyncResponse(
            cursor: 20,
            tombstones: [Tombstone(entity: "list", id: "list_a", deletedAt: 900)]
        )

        let merged = SyncMerger.merge(state: state, response: response, snapshot: [], now: now)

        XCTAssertTrue(merged.lists.isEmpty)
        XCTAssertTrue(merged.tasks.isEmpty)
        XCTAssertEqual(merged.tombstones.count, 1)
        XCTAssertEqual(merged.tombstones.first?.entity, "list")
    }

    func testMergeDropsOrphanTasksAndWritesTombstone() {
        let state = AppState(
            lists: [],
            tasks: [makeTask(id: "task_orphan", listId: "list_missing", updatedAt: 400)]
        )
        let response = SyncResponse(cursor: 30)

        let merged = SyncMerger.merge(state: state, response: response, snapshot: [], now: now)

        XCTAssertTrue(merged.tasks.isEmpty)
        let tombstone = merged.tombstones.first { $0.id == "task_orphan" }
        XCTAssertEqual(tombstone?.entity, "task")
        XCTAssertEqual(tombstone?.deletedAt, now)
    }

    @MainActor
    func testRecurringTaskCompletionAdvancesDueDateAndCreatesInstance() {
        let list = makeList(id: "list_a")
        let task = TodoTask(
            id: "task_1",
            listId: list.id,
            title: "周报",
            createdAt: 10,
            updatedAt: 10,
            dueDate: "2026-12-18",
            recurrence: Recurrence(kind: "weekly")
        )
        let persistence = InMemoryStatePersistence(state: AppState(lists: [list], tasks: [task]))
        let store = AppStore(api: NoopAPIClient(), persistence: persistence)

        store.toggleTask(id: "task_1")

        XCTAssertEqual(store.state.tasks.count, 2)
        let original = store.state.tasks.first { $0.id == "task_1" }
        XCTAssertEqual(original?.completed, false)
        XCTAssertEqual(original?.dueDate, "2026-12-25")
        XCTAssertEqual(original?.recurrence?.kind, "weekly")
        let instance = store.state.tasks.first { $0.id != "task_1" }
        XCTAssertEqual(instance?.completed, true)
        XCTAssertNil(instance?.recurrence)
    }
}

private final class NoopAPIClient: TodoAPIClient {
    func login(email: String, password: String) async throws -> Session {
        Session(token: "t", email: email)
    }

    func register(email: String, password: String) async throws -> Session {
        Session(token: "t", email: email)
    }

    func sync(token: String, cursor: Int64, batchId: String, changes: SyncChanges) async throws -> SyncResponse {
        SyncResponse(cursor: cursor)
    }

    func logout(token: String) async throws {}

    func changePassword(token: String, currentPassword: String, newPassword: String) async throws -> Int {
        0
    }

    func sessions(token: String) async throws -> [SessionInfo] {
        []
    }

    func revokeSession(token: String, sessionID: String) async throws {}

    func revokeOtherSessions(token: String) async throws -> Int {
        0
    }
}
