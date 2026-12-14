import SwiftUI

struct SyncSheetView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                if let session = store.state.session {
                    Section("账号") {
                        LabeledContent("邮箱", value: session.email)
                        LabeledContent("状态") {
                            SyncStatusBadge(phase: store.syncPhase)
                        }
                    }

                    Section("同步") {
                        LabeledContent("待同步", value: "\(store.state.pending.count) 项")
                        LabeledContent("游标") {
                            Text("\(store.state.cursor)").font(DS.Fonts.monoBody)
                        }
                        LabeledContent("上次同步", value: lastSyncLabel)
                        if let error = store.syncState.error {
                            Text(error)
                                .font(DS.Fonts.caption)
                                .foregroundStyle(DS.Colors.danger)
                        }
                    }

                    Section {
                        Button {
                            Task { await store.syncNow() }
                        } label: {
                            Text(store.syncState.syncing ? "同步中…" : "立即同步")
                                .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                        }
                        .disabled(store.syncState.syncing)

                        Button("退出登录", role: .destructive) {
                            Task {
                                await store.logout()
                                dismiss()
                            }
                        }
                        .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                    }
                } else {
                    Section {
                        Text("当前为离线使用，数据只保存在本机。登录后可与其他设备增量同步。")
                            .font(DS.Fonts.body)
                            .foregroundStyle(DS.Colors.textSecondary)
                        Button {
                            store.requestLogin()
                            dismiss()
                        } label: {
                            Text("登录 / 注册")
                                .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                        }
                    }
                }

                Section("服务器") {
                    Text(AppConfig.apiBaseURL.absoluteString)
                        .font(DS.Fonts.monoCaption)
                        .foregroundStyle(DS.Colors.textMuted)
                }
            }
            .scrollContentBackground(.hidden)
            .background(DS.Colors.bgBase)
            .navigationTitle("同步")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("关闭") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private var lastSyncLabel: String {
        guard let timestamp = store.syncState.lastSyncAt ?? store.state.lastSyncAt else {
            return "尚未同步"
        }
        return DateKeys.timeLabel(timestamp)
    }
}

#Preview {
    SyncSheetView().environmentObject(AppStore())
}
