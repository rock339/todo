import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// 网络层错误；status 为 nil 表示传输失败。
enum APIError: Error, Equatable {
    case network
    case unauthorized
    case status(Int, String)
    case decoding

    var message: String {
        switch self {
        case .network: return "网络不可用，请检查服务器地址或网络"
        case .unauthorized: return "邮箱或密码不正确"
        case .status(_, let message): return message
        case .decoding: return "服务端响应格式不正确"
        }
    }
}

protocol TodoAPIClient {
    func login(email: String, password: String) async throws -> Session
    func register(email: String, password: String) async throws -> Session
    func sync(token: String, cursor: Int64, batchId: String, changes: SyncChanges) async throws -> SyncResponse
    func logout(token: String) async throws
    func changePassword(token: String, currentPassword: String, newPassword: String) async throws -> Int
    func sessions(token: String) async throws -> [SessionInfo]
    func revokeSession(token: String, sessionID: String) async throws
    func revokeOtherSessions(token: String) async throws -> Int
}

enum AppConfig {
    /// 默认指向模拟器可访问的本机同步服务；可在 Info.plist 的 TodoAPIBaseURL 覆盖。
    static let defaultBaseURL = URL(string: "http://127.0.0.1:8080")!

    static let apiBaseURL: URL = {
        if let raw = Bundle.main.object(forInfoDictionaryKey: "TodoAPIBaseURL") as? String,
           let url = URL(string: raw) {
            return url
        }
        return defaultBaseURL
    }()
}

/// 只调用 server 暴露的 API，JSON 结构见 clients/README.md 与 docs/api.md。
struct URLSessionAPIClient: TodoAPIClient {

    private let baseURL: URL
    private let session: URLSession
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()

    init(baseURL: URL = AppConfig.apiBaseURL, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.session = session
    }

    func login(email: String, password: String) async throws -> Session {
        let response: AuthResponse = try await post(
            path: "api/auth/login",
            body: AuthRequest(email: email, password: password),
            token: nil
        )
        guard !response.token.isEmpty else { throw APIError.decoding }
        return Session(token: response.token, email: response.email, role: response.role)
    }

    func register(email: String, password: String) async throws -> Session {
        let response: AuthResponse = try await post(
            path: "api/auth/register",
            body: AuthRequest(email: email, password: password),
            token: nil
        )
        guard !response.token.isEmpty else { throw APIError.decoding }
        return Session(token: response.token, email: response.email, role: response.role)
    }

    func sync(token: String, cursor: Int64, batchId: String, changes: SyncChanges) async throws -> SyncResponse {
        let body = SyncRequest(cursor: cursor, batchId: batchId, changes: changes)
        return try await post(path: "api/sync", body: body, token: token)
    }

    func logout(token: String) async throws {
        _ = try await perform(method: "POST", path: "api/auth/logout", body: nil, token: token)
    }

    func changePassword(token: String, currentPassword: String, newPassword: String) async throws -> Int {
        struct Body: Encodable {
            let currentPassword: String
            let newPassword: String
        }
        struct Response: Decodable {
            let revokedSessions: Int
        }
        let response: Response = try await post(
            path: "api/auth/password",
            body: Body(currentPassword: currentPassword, newPassword: newPassword),
            token: token
        )
        return response.revokedSessions
    }

    func sessions(token: String) async throws -> [SessionInfo] {
        struct Response: Decodable {
            let sessions: [SessionInfo]
        }
        let response: Response = try await get(path: "api/sessions", token: token)
        return response.sessions
    }

    func revokeSession(token: String, sessionID: String) async throws {
        let encoded = sessionID.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? sessionID
        _ = try await perform(method: "DELETE", path: "api/sessions/\(encoded)", body: nil, token: token)
    }

    func revokeOtherSessions(token: String) async throws -> Int {
        struct Response: Decodable {
            let revoked: Int
        }
        let data = try await perform(method: "DELETE", path: "api/sessions", body: nil, token: token)
        do {
            return try decoder.decode(Response.self, from: data).revoked
        } catch {
            throw APIError.decoding
        }
    }

    // MARK: - 传输

    private func post<Body: Encodable, Response: Decodable>(
        path: String,
        body: Body,
        token: String?
    ) async throws -> Response {
        let data: Data
        do {
            data = try encoder.encode(body)
        } catch {
            throw APIError.decoding
        }
        let responseData = try await perform(method: "POST", path: path, body: data, token: token)
        do {
            return try decoder.decode(Response.self, from: responseData)
        } catch {
            throw APIError.decoding
        }
    }

    private func get<Response: Decodable>(path: String, token: String?) async throws -> Response {
        let data = try await perform(method: "GET", path: path, body: nil, token: token)
        do {
            return try decoder.decode(Response.self, from: data)
        } catch {
            throw APIError.decoding
        }
    }

    private func perform(method: String, path: String, body: Data?, token: String?) async throws -> Data {
        var request = URLRequest(url: baseURL.appendingPathComponent(path))
        request.httpMethod = method
        if body != nil {
            request.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        }
        if let token {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        request.httpBody = body

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw APIError.network
        }

        guard let http = response as? HTTPURLResponse else { throw APIError.decoding }
        guard (200..<300).contains(http.statusCode) else {
            let message = (try? decoder.decode(APIErrorBody.self, from: data))?.error
            if http.statusCode == 401 { throw APIError.unauthorized }
            throw APIError.status(http.statusCode, message ?? "请求失败（\(http.statusCode)）")
        }
        return data
    }
}
