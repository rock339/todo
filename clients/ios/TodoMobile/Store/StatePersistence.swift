import Foundation

protocol StatePersistence {
    func load() -> AppState
    func save(_ state: AppState)
}

/// 本地缓存：整个 AppState 序列化成一个 JSON 文件（与 Android 端 JSON 缓存策略一致）。
final class FileStatePersistence: StatePersistence {

    private let fileURL: URL

    init(fileName: String = "state.json") {
        let fileManager = FileManager.default
        let base = fileManager.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSTemporaryDirectory())
        let directory = base.appendingPathComponent("TodoMobile", isDirectory: true)
        try? fileManager.createDirectory(at: directory, withIntermediateDirectories: true)
        fileURL = directory.appendingPathComponent(fileName)
    }

    func load() -> AppState {
        guard let data = try? Data(contentsOf: fileURL) else { return .empty }
        return (try? JSONDecoder().decode(AppState.self, from: data)) ?? .empty
    }

    func save(_ state: AppState) {
        guard let data = try? JSONEncoder().encode(state) else { return }
        try? data.write(to: fileURL, options: .atomic)
    }
}

/// 测试用的内存实现，避免 XCTest 依赖真实文件系统。
final class InMemoryStatePersistence: StatePersistence {

    private(set) var state: AppState

    init(state: AppState = .empty) {
        self.state = state
    }

    func load() -> AppState { state }

    func save(_ state: AppState) { self.state = state }
}
