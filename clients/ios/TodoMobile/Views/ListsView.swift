import SwiftUI

struct ListsView: View {
    @EnvironmentObject private var store: AppStore

    @State private var showNewList = false
    @State private var newListName = ""
    @State private var showRename = false
    @State private var renameTarget: TodoList?
    @State private var renameText = ""
    @State private var deleteTarget: TodoList?

    var body: some View {
        List {
            Section {
                ForEach(SmartList.allCases) { smart in
                    NavigationLink(value: smart) {
                        HStack(spacing: DS.Space.x3) {
                            Image(systemName: smart.symbol)
                                .foregroundStyle(DS.Colors.accent)
                                .frame(width: DS.Size.icon, height: DS.Size.icon)
                            Text(smart.label)
                                .font(DS.Fonts.subtitle)
                                .foregroundStyle(DS.Colors.textPrimary)
                            Spacer()
                            CountBadge(count: count(for: smart))
                        }
                        .frame(minHeight: DS.Size.hitArea)
                    }
                }
            } header: {
                Text("智能清单")
                    .font(DS.Fonts.caption)
                    .foregroundStyle(DS.Colors.textMuted)
            }

            Section {
                ForEach(store.state.lists) { list in
                    NavigationLink(value: list) {
                        HStack(spacing: DS.Space.x3) {
                            Circle()
                                .fill(DS.Colors.fromHex(list.color))
                                .frame(width: DS.Space.x3, height: DS.Space.x3)
                            Text(list.name)
                                .font(DS.Fonts.subtitle)
                                .foregroundStyle(DS.Colors.textPrimary)
                            Spacer()
                            CountBadge(count: store.incompleteCount(listId: list.id))
                        }
                        .frame(minHeight: DS.Size.hitArea)
                    }
                    .swipeActions(edge: .trailing) {
                        Button(role: .destructive) {
                            deleteTarget = list
                        } label: {
                            Label("删除", systemImage: "trash")
                        }
                        Button {
                            renameTarget = list
                            renameText = list.name
                            showRename = true
                        } label: {
                            Label("重命名", systemImage: "pencil")
                        }
                        .tint(DS.Colors.accent)
                    }
                }

                Button {
                    newListName = ""
                    showNewList = true
                } label: {
                    Label("新建清单", systemImage: "plus")
                        .font(DS.Fonts.subtitle)
                        .foregroundStyle(DS.Colors.accent)
                        .frame(minHeight: DS.Size.hitArea)
                }
            } header: {
                HStack {
                    Text("清单")
                        .font(DS.Fonts.caption)
                        .foregroundStyle(DS.Colors.textMuted)
                    Spacer()
                    CountBadge(count: store.state.lists.count)
                }
            } footer: {
                Text("共 \(store.state.tasks.count) 个任务，其中 \(store.state.tasks.filter { !$0.completed }.count) 个未完成")
                    .font(DS.Fonts.caption)
                    .foregroundStyle(DS.Colors.textMuted)
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(DS.Colors.bgBase)
        .navigationTitle("待办")
        .alert("新建清单", isPresented: $showNewList) {
            TextField("名称", text: $newListName)
            Button("创建") {
                if !newListName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    store.addList(newListName)
                }
            }
            Button("取消", role: .cancel) {}
        } message: {
            Text("清单用来归类任务，例如「工作」「购物」")
        }
        .alert("重命名清单", isPresented: $showRename) {
            TextField("名称", text: $renameText)
            Button("保存") {
                if let target = renameTarget {
                    store.renameList(id: target.id, name: renameText)
                }
            }
            Button("取消", role: .cancel) {}
        }
        .alert(
            "删除清单「\(deleteTarget?.name ?? "")」？",
            isPresented: Binding(
                get: { deleteTarget != nil },
                set: { if !$0 { deleteTarget = nil } }
            )
        ) {
            Button("删除", role: .destructive) {
                if let target = deleteTarget {
                    store.deleteList(id: target.id)
                }
                deleteTarget = nil
            }
            Button("取消", role: .cancel) {
                deleteTarget = nil
            }
        } message: {
            Text("清单内的任务会一并删除，并在其他设备同步删除。")
        }
    }

    private func count(for smart: SmartList) -> Int {
        switch smart {
        case .myDay: return store.myDayCount
        case .important: return store.importantCount
        case .planned: return store.plannedCount
        }
    }
}

#Preview {
    NavigationStack {
        ListsView().environmentObject(AppStore())
    }
}
