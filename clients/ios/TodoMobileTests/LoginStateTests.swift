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
        var sessionsResult: Result<[SessionInfo], APIError> = .success([])
        var changePasswordResult: Result<Int, APIError> = .success(1)
        var revokeOtherResult: Result<Int, APIError> = .success(0)
        var revokeError: APIError? = nil
        var logoutError: APIError? = nil

        private(set) var lastCursor: Int64?
        private(set) var lastBatchId: String?
        private(set) var lastChanges: SyncChanges?
        private(set) var revokedSessionIDs: [String] = []
        private(set) var logoutCalls = 0
        private(set) var lastPasswordChange: (String, String)?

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

        func logout(token: String) async throws {
            logoutCalls += 1
            if let logoutError { throw logoutError }
        }

        func changePassword(token: String, currentPassword: String, newPassword: String) async throws -> Int {
            lastPasswordChange = (currentPassword, newPassword)
            return try changePasswordResult.get()
        }

        func sessions(token: String) async throws -> [SessionInfo] {
            try sessionsResult.get()
        }

        func revokeSession(token: String, sessionID: String) async throws {
            if let revokeError { throw revokeError }
            revokedSessionIDs.append(sessionID)
        }

        func revokeOtherSessions(token: String) async throws -> Int {
            try revokeOtherResult.get()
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
        let (store, api, _) = makeStore()
        _ = await store.login(email: "me@example.com", password: "12345678")
        _ = store.addList("工作")
        XCTAssertFalse(store.state.pending.isEmpty)

        await store.logout()

        XCTAssertEqual(api.logoutCalls, 1)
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

    func testChangePasswordSuccessRevokesOtherSessionsAndReloads() async {
        let api = FakeAPIClient()
        api.changePasswordResult = .success(2)
        api.sessionsResult = .success([
            SessionInfo(id: "s1", userAgent: "Mac", ip: "127.0.0.1", current: true),
        ])
        let (store, _, _) = makeStore(
            state: AppState(session: Session(token: "token-1", email: "me@example.com")),
            api: api
        )

        let ok = await store.changePassword(currentPassword: "password123", newPassword: "newpassword123")

        XCTAssertTrue(ok)
        XCTAssertEqual(api.lastPasswordChange?.0, "password123")
        XCTAssertEqual(api.lastPasswordChange?.1, "newpassword123")
        XCTAssertEqual(store.accountMessage, "密码已更新，其他 2 个设备已退出")
        XCTAssertEqual(store.sessions.count, 1)
        XCTAssertFalse(store.accountBusy)
    }

    func testChangePasswordFailureSurfacesServerMessage() async {
        let api = FakeAPIClient()
        api.changePasswordResult = .failure(.status(400, "current password is incorrect"))
        let (store, _, _) = makeStore(
            state: AppState(session: Session(token: "token-1", email: "me@example.com")),
            api: api
        )

        let ok = await store.changePassword(currentPassword: "wrong", newPassword: "newpassword123")

        XCTAssertFalse(ok)
        XCTAssertEqual(store.accountError, "current password is incorrect")
        XCTAssertNil(store.accountMessage)
    }

    func testRevokeSessionCallsAPIAndReloads() async {
        let api = FakeAPIClient()
        api.sessionsResult = .success([
            SessionInfo(id: "s1", userAgent: "Mac", current: true),
            SessionInfo(id: "s2", userAgent: "iPhone", current: false),
        ])
        let (store, _, _) = makeStore(
            state: AppState(session: Session(token: "token-1", email: "me@example.com")),
            api: api
        )

        await store.loadSessions()
        XCTAssertEqual(store.sessions.count, 2)

        api.sessionsResult = .success([SessionInfo(id: "s1", userAgent: "Mac", current: true)])
        await store.revokeSession(id: "s2")

        XCTAssertEqual(api.revokedSessionIDs, ["s2"])
        XCTAssertEqual(store.accountMessage, "该设备已退出登录")
        XCTAssertEqual(store.sessions.map(\.id), ["s1"])
    }
}
