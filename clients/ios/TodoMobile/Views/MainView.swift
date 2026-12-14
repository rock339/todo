import SwiftUI

/// 主界面：清单列表为根，任务列表与任务详情通过 NavigationStack 下钻。
struct MainView: View {
    @EnvironmentObject private var store: AppStore
    @State private var showSyncSheet = false

    var body: some View {
        NavigationStack {
            ListsView()
                .navigationTitle("待办")
                .navigationBarTitleDisplayMode(.large)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            showSyncSheet = true
                        } label: {
                            SyncStatusBadge(phase: store.syncPhase)
                        }
                        .accessibilityIdentifier("sync-status")
                    }
                }
                .navigationDestination(for: TodoList.self) { list in
                    TasksView(list: list, smart: nil)
                }
                .navigationDestination(for: SmartList.self) { smart in
                    TasksView(list: nil, smart: smart)
                }
                .navigationDestination(for: TodoTask.self) { task in
                    TaskDetailView(taskID: task.id)
                }
                .sheet(isPresented: $showSyncSheet) {
                    SyncSheetView()
                }
        }
    }
}

#Preview {
    MainView().environmentObject(AppStore())
}
