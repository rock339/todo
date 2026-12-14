import SwiftUI

struct TasksView: View {
    let list: TodoList?
    let smart: SmartList?

    @EnvironmentObject private var store: AppStore
    @State private var draft = ""

    private var tasks: [TodoTask] {
        store.tasks(forList: list?.id, smart: smart)
    }

    private var title: String {
        list?.name ?? smart?.label ?? "任务"
    }

    private var emptyText: String {
        if list != nil { return "这个清单还没有任务，在下方输入标题即可添加" }
        switch smart {
        case .myDay: return "今天还没有安排任务，在任意任务详情里加入「我的一天」"
        case .important: return "还没有标记为重要的任务"
        case .planned: return "还没有设置截止日期的任务"
        case .none: return "还没有任务"
        }
    }

    var body: some View {
        Group {
            if tasks.isEmpty {
                VStack {
                    Text(emptyText)
                        .font(DS.Fonts.body)
                        .foregroundStyle(DS.Colors.textSecondary)
                        .multilineTextAlignment(.center)
                    Spacer()
                }
                .padding(DS.Space.x6)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(DS.Colors.bgBase)
            } else {
                List {
                    ForEach(tasks) { task in
                        row(task)
                            .listRowInsets(
                                EdgeInsets(
                                    top: 0,
                                    leading: DS.Space.x1,
                                    bottom: 0,
                                    trailing: DS.Space.x1
                                )
                            )
                            .listRowBackground(DS.Colors.surface)
                            .swipeActions(edge: .trailing) {
                                Button(role: .destructive) {
                                    store.deleteTask(id: task.id)
                                } label: {
                                    Label("删除", systemImage: "trash")
                                }
                            }
                    }
                }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
                .background(DS.Colors.bgBase)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let list {
                addBar(listId: list.id)
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
    }

    private func row(_ task: TodoTask) -> some View {
        HStack(spacing: DS.Space.x2) {
            Button {
                store.toggleTask(id: task.id)
            } label: {
                Image(systemName: task.completed ? "checkmark.circle.fill" : "circle")
                    .font(.system(size: DS.Size.icon))
                    .foregroundStyle(task.completed ? DS.Colors.success : DS.Colors.textMuted)
                    .frame(width: DS.Size.hitArea, height: DS.Size.hitArea)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("toggle-\(task.id)")
            .accessibilityLabel(task.completed ? "标记未完成：\(task.title)" : "完成：\(task.title)")

            NavigationLink(value: task) {
                VStack(alignment: .leading, spacing: DS.Space.x1) {
                    Text(task.title)
                        .font(DS.Fonts.subtitle)
                        .foregroundStyle(task.completed ? DS.Colors.textMuted : DS.Colors.textPrimary)
                        .strikethrough(task.completed, color: DS.Colors.textMuted)
                        .lineLimit(2)
                    metaRow(task)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, DS.Space.x2)
            }
            .buttonStyle(.plain)

            Button {
                store.setImportant(id: task.id, important: !task.important)
            } label: {
                Image(systemName: task.important ? "star.fill" : "star")
                    .font(.system(size: 18))
                    .foregroundStyle(task.important ? DS.Colors.warning : DS.Colors.textMuted)
                    .frame(width: DS.Size.hitArea, height: DS.Size.hitArea)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("star-\(task.id)")
        }
    }

    @ViewBuilder
    private func metaRow(_ task: TodoTask) -> some View {
        let today = DateKeys.todayKey()
        HStack(spacing: DS.Space.x2) {
            if let due = task.dueDate {
                Text(DateKeys.formatDueLabel(due, today: today))
                    .font(DS.Fonts.caption)
                    .foregroundStyle(
                        !task.completed && DateKeys.isOverdue(due) ? DS.Colors.danger : DS.Colors.textSecondary
                    )
            }
            if let recurrence = task.recurrence {
                Text(RecurrenceRules.label(recurrence))
                    .font(DS.Fonts.caption)
                    .foregroundStyle(DS.Colors.textSecondary)
            }
            if task.myDayDate == today {
                Text("我的一天")
                    .font(DS.Fonts.caption)
                    .foregroundStyle(DS.Colors.textSecondary)
            }
        }
    }

    private func addBar(listId: String) -> some View {
        HStack(spacing: DS.Space.x2) {
            TextField("添加任务", text: $draft)
                .font(DS.Fonts.subtitle)
                .padding(.horizontal, DS.Space.x3)
                .frame(minHeight: DS.Size.hitArea)
                .background(DS.Colors.surfaceSubtle)
                .clipShape(RoundedRectangle(cornerRadius: DS.Radius.r2))
                .submitLabel(.done)
                .onSubmit { commit(listId: listId) }

            Button {
                commit(listId: listId)
            } label: {
                Image(systemName: "plus.circle.fill")
                    .font(.system(size: 28))
                    .foregroundStyle(draft.trimmingCharacters(in: .whitespaces).isEmpty ? DS.Colors.textMuted : DS.Colors.accent)
                    .frame(width: DS.Size.hitArea, height: DS.Size.hitArea)
            }
            .buttonStyle(.plain)
            .disabled(draft.trimmingCharacters(in: .whitespaces).isEmpty)
            .accessibilityIdentifier("add-task")
        }
        .padding(.horizontal, DS.Space.x4)
        .padding(.vertical, DS.Space.x2)
        .background(DS.Colors.surface)
        .overlay(alignment: .top) {
            Rectangle()
                .fill(DS.Colors.border)
                .frame(height: DS.Size.divider)
        }
    }

    private func commit(listId: String) {
        let title = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty else { return }
        store.addTask(listId: listId, title: title)
        draft = ""
    }
}

#Preview {
    NavigationStack {
        TasksView(
            list: TodoList(id: "list_a", name: "工作", color: "#2564cf", createdAt: 1, updatedAt: 1),
            smart: nil
        )
        .environmentObject(AppStore())
    }
}
