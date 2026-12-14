import XCTest
@testable import TodoMobile

/// 登录状态机测试：验证会话写入/清除、错误文案、离线模式与同步参数。
@MainActor
final class LoginStateTests: XCTestCase {

    private final class FakeAPIClient: TodoAPIClient {
        var loginResult: Result<Session, APIError> = .success(
            Session(token: "token-1", email: "me@example.com")
        )
        var registerResult: Result<Session, APIError> = .success(
            Session(token: "token-2", email: "new@example.com")
        )
        var syncResult: Result<SyncResponse, APIError> = .success(SyncResponse(cursor: 5))

        private(set) var lastCursor: Int64?
        private(set) var lastBatchId: String?
        private(set) var lastChanges: SyncChanges?

        func login(email: String, password: String) async throws -> Session {
            try loginResult.get()
        }

        func register(email: String, password: String) async throws -> Session {
            try registerResult.get()
        }

        func sync(token: String, cursor: Int64, batchId: String, changes: SyncChanges) async throws -> SyncResponse {
            lastCursor = cursor
            lastBatchId = batchId
            lastChanges = changes
            return try syncResult.get()
        }
    }

    private func makeStore(
        state: AppState = .empty,
        api: FakeAPIClient = FakeAPIClient()
    ) -> (AppStore, FakeAPIClient, InMemoryStatePersistence) {
        let persistence = InMemoryStatePersistence(state: state)
        let store = AppStore(api: api, persistence: persistence)
        return (store, api, persistence)
    }

    func testLoginSuccessStoresSessionResetsCursorAndPersists() async {
        let (store, _, persistence) = makeStore(state: AppState(cursor: 42))

        let ok = await store.login(email: " me@example.com ", password: "12345678")

        XCTAssertTrue(ok)
        XCTAssertEqual(store.state.session, Session(token: "token-1", email: "me@example.com"))
        XCTAssertEqual(store.state.cursor, 0)
        XCTAssertFalse(store.state.offlineMode)
        XCTAssertNil(store.authError)
        XCTAssertFalse(store.authBusy)
        XCTAssertEqual(persistence.state.session?.token, "token-1")
    }

    func testLoginUnauthorizedSurfacesMessageAndKeepsSignedOut() async {
        let api = FakeAPIClient()
        api.loginResult = .failure(.unauthorized)
        let (store, _, _) = makeStore(api: api)

        let ok = await store.login(email: "me@example.com", password: "wrong-pass")

        XCTAssertFalse(ok)
        XCTAssertNil(store.state.session)
        XCTAssertEqual(store.authError, "邮箱或密码不正确")
        XCTAssertFalse(store.authBusy)
    }

    func testRegisterConflictSurfacesDuplicateEmailMessage() async {
        let api = FakeAPIClient()
        api.registerResult = .failure(.status(409, "email already registered"))
        let (store, _, _) = makeStore(api: api)

        let ok = await store.register(email: "me@example.com", password: "12345678")

        XCTAssertFalse(ok)
        XCTAssertEqual(store.authError, "该邮箱已注册，请直接登录")
        XCTAssertNil(store.state.session)
    }

    func testOfflineModeAndReturnToAuth() async {
        let (store, _, _) = makeStore()

        store.continueOffline()
        XCTAssertTrue(store.state.offlineMode)
        XCTAssertNil(store.state.session)

        store.requestLogin()
        XCTAssertFalse(store.state.offlineMode)
    }

    func testLogoutClearsSessionButKeepsLocalDataAndPending() async {
        let (store, _, _) = makeStore()
        _ = await store.login(email: "me@example.com", password: "12345678")
        _ = store.addList("工作")
        XCTAssertFalse(store.state.pending.isEmpty)

        store.logout()

        XCTAssertNil(store.state.session)
        XCTAssertEqual(store.state.cursor, 0)
        XCTAssertEqual(store.state.lists.count, 1)
        XCTAssertFalse(store.state.pending.isEmpty)
    }

    func testSyncPassesStoredCursorAndNonEmptyBatchId() async {
        let api = FakeAPIClient()
        api.syncResult = .success(SyncResponse(cursor: 9))
        let (store, _, _) = makeStore(
            state: AppState(session: Session(token: "token-1", email: "me@example.com"), cursor: 7),
            api: api
        )

        await store.syncNow()

        XCTAssertEqual(api.lastCursor, 7)
        XCTAssertEqual(api.lastBatchId?.isEmpty, false)
        XCTAssertEqual(store.state.cursor, 9)
        XCTAssertNotNil(store.state.lastSyncAt)
        XCTAssertNil(store.syncState.error)
    }

    func testSyncUnauthorizedClearsSession() async {
        let api = FakeAPIClient()
        api.syncResult = .failure(.unauthorized)
        let (store, _, persistence) = makeStore(
            state: AppState(session: Session(token: "token-1", email: "me@example.com"), cursor: 3),
            api: api
        )

        await store.syncNow()

        XCTAssertNil(store.state.session)
        XCTAssertEqual(store.syncState.error, "登录已过期，请重新登录")
        XCTAssertNil(persistence.state.session)
    }
}
