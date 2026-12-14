import SwiftUI

/// 账户与安全：账号信息、修改密码、登录设备与退出登录。
struct AccountView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss

    @State private var currentPassword = ""
    @State private var newPassword = ""

    var body: some View {
        NavigationStack {
            List {
                Section("账号") {
                    LabeledContent("邮箱", value: store.state.session?.email ?? "—")
                    LabeledContent("角色", value: store.state.session?.role == "admin" ? "管理员" : "用户")
                    LabeledContent("待同步", value: "\(store.state.pending.count) 项")
                    LabeledContent("上次同步", value: lastSyncLabel)
                }

                Section("修改密码") {
                    SecureField("当前密码", text: $currentPassword)
                    SecureField("新密码（至少 8 位）", text: $newPassword)
                    Button {
                        Task {
                            let ok = await store.changePassword(
                                currentPassword: currentPassword,
                                newPassword: newPassword
                            )
                            if ok {
                                currentPassword = ""
                                newPassword = ""
                            }
                        }
                    } label: {
                        Text(store.accountBusy ? "提交中…" : "更新密码")
                            .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                    }
                    .disabled(
                        store.accountBusy ||
                        currentPassword.isEmpty ||
                        newPassword.count < 8
                    )
                }

                Section("登录设备") {
                    if store.sessions.isEmpty {
                        Text("暂无活跃会话")
                            .font(DS.Fonts.body)
                            .foregroundStyle(DS.Colors.textMuted)
                    }
                    ForEach(store.sessions) { session in
                        HStack(alignment: .top, spacing: DS.Space.x3) {
                            Image(systemName: "desktopcomputer")
                                .foregroundStyle(DS.Colors.textMuted)
                            VStack(alignment: .leading, spacing: DS.Space.x1) {
                                HStack(spacing: DS.Space.x2) {
                                    Text(deviceLabel(session.userAgent))
                                        .font(DS.Fonts.body)
                                        .foregroundStyle(DS.Colors.textPrimary)
                                    if session.current {
                                        Text("当前设备")
                                            .font(DS.Fonts.caption)
                                            .foregroundStyle(DS.Colors.accent)
                                            .padding(.horizontal, DS.Space.x2)
                                            .background(DS.Colors.accentSoft)
                                            .clipShape(Capsule())
                                    }
                                }
                                Text("\(session.ip.isEmpty ? "未知 IP" : session.ip) · 最近活跃 \(DateKeys.formatDateTime(session.lastSeenAt))")
                                    .font(DS.Fonts.caption)
                                    .foregroundStyle(DS.Colors.textMuted)
                            }
                            Spacer()
                            if !session.current {
                                Button("吊销", role: .destructive) {
                                    Task { await store.revokeSession(id: session.id) }
                                }
                                .disabled(store.accountBusy)
                            }
                        }
                    }
                    Button {
                        Task { await store.loadSessions() }
                    } label: {
                        Text("刷新设备列表")
                            .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                    }
                    .disabled(store.accountBusy)

                    Button {
                        Task { await store.revokeOtherSessions() }
                    } label: {
                        Text("退出其他设备")
                            .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                    }
                    .disabled(store.accountBusy || !store.sessions.contains { !$0.current })
                }

                if let message = store.accountMessage {
                    Section {
                        Text(message)
                            .font(DS.Fonts.caption)
                            .foregroundStyle(DS.Colors.success)
                    }
                }
                if let error = store.accountError {
                    Section {
                        Text(error)
                            .font(DS.Fonts.caption)
                            .foregroundStyle(DS.Colors.danger)
                    }
                }

                Section {
                    Button("退出登录", role: .destructive) {
                        Task {
                            await store.logout()
                            dismiss()
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                }
            }
            .scrollContentBackground(.hidden)
            .background(DS.Colors.bgBase)
            .navigationTitle("账户与安全")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("关闭") { dismiss() }
                }
            }
            .task {
                await store.loadSessions()
            }
        }
    }

    private var lastSyncLabel: String {
        guard let timestamp = store.state.lastSyncAt else { return "尚未同步" }
        return DateKeys.formatDateTime(timestamp)
    }

    private func deviceLabel(_ userAgent: String) -> String {
        let ua = userAgent.lowercased()
        if ua.isEmpty { return "未知设备" }
        if ua.contains("iphone") { return "iPhone" }
        if ua.contains("ipad") { return "iPad" }
        if ua.contains("android") { return "Android" }
        if ua.contains("mac os") || ua.contains("macintosh") { return "Mac" }
        if ua.contains("windows") { return "Windows" }
        if ua.contains("linux") { return "Linux" }
        return "浏览器"
    }
}

#Preview {
    AccountView().environmentObject(AppStore())
}
