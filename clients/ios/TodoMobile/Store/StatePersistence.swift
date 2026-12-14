import Foundation

protocol StatePersistence {
    func load() -> AppState
    func save(_ state: AppState)
    /// 上次 load() 发现文件损坏时的备份文件名；nil 表示没有损坏。
    var lastCorruptionBackup: String? { get }
}

/// 本地缓存：整个 AppState 序列化成一个 JSON 文件（与 Android 端 JSON 缓存策略一致）。
final class FileStatePersistence: StatePersistence {

    private let fileURL: URL
    private(set) var lastCorruptionBackup: String?

    init(fileName: String = "state.json") {
        let fileManager = FileManager.default
        let base = fileManager.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSTemporaryDirectory())
        let directory = base.appendingPathComponent("TodoMobile", isDirectory: true)
        try? fileManager.createDirectory(at: directory, withIntermediateDirectories: true)
        fileURL = directory.appendingPathComponent(fileName)
    }

    func load() -> AppState {
        lastCorruptionBackup = nil
        guard let data = try? Data(contentsOf: fileURL) else { return .empty }
        do {
            return try JSONDecoder().decode(AppState.self, from: data)
        } catch {
            // 解析失败不能当成空数据然后被下一次保存覆盖：先留一份原件。
            let stamp = Int(Date().timeIntervalSince1970)
            let backup = fileURL.deletingLastPathComponent()
                .appendingPathComponent("\(fileURL.lastPathComponent).corrupt-\(stamp)")
            if (try? data.write(to: backup, options: .atomic)) != nil {
                lastCorruptionBackup = backup.lastPathComponent
            }
            return .empty
        }
    }

    func save(_ state: AppState) {
        guard let data = try? JSONEncoder().encode(state) else { return }
        try? data.write(to: fileURL, options: .atomic)
    }
}

/// 测试用的内存实现，避免 XCTest 依赖真实文件系统。
final class InMemoryStatePersistence: StatePersistence {

    private(set) var state: AppState
    var lastCorruptionBackup: String? { nil }

    init(state: AppState = .empty) {
        self.state = state
    }

    func load() -> AppState { state }

    func save(_ state: AppState) { self.state = state }
}
