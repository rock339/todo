import SwiftUI

/// 未登录且未选择离线模式时先展示登录页；否则进入主界面。
struct RootView: View {
    @EnvironmentObject private var store: AppStore

    var body: some View {
        Group {
            if store.state.session == nil && !store.state.offlineMode {
                AuthView()
            } else {
                MainView()
            }
        }
        .background(DS.Colors.bgBase)
    }
}

#Preview {
    RootView().environmentObject(AppStore())
}
