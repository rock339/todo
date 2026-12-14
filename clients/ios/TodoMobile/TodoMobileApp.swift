import SwiftUI

@main
struct TodoMobileApp: App {

    @StateObject private var store = AppStore()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .tint(DS.Colors.accent)
        }
        .onChange(of: scenePhase) { _, phase in
            guard phase == .active else { return }
            store.clearStaleMyDay()
            Task { await store.syncNow() }
        }
    }
}
