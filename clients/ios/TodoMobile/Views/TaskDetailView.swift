import SwiftUI

/// 任务详情：标题、重要、我的一天、截止日期、重复规则与删除。
/// 采用系统 Form 承载原生控件，颜色/间距通过 DS 变量覆盖；这是对设计规范的有意偏离：
/// 原生表单控件的点击与排版由系统保证，重写反而降低可访问性。
struct TaskDetailView: View {
    let taskID: String

    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var loaded = false

    private var task: TodoTask? {
        store.state.tasks.first(where: { $0.id == taskID })
    }

    var body: some View {
        Form {
            if let task {
                Section("任务") {
                    TextField("标题", text: $title, axis: .vertical)
                        .font(DS.Fonts.subtitle)
                        .foregroundStyle(DS.Colors.textPrimary)
                        .onSubmit { store.setTitle(id: task.id, title: title) }
                        .accessibilityIdentifier("detail-title")
                }

                Section("属性") {
                    Toggle("标记为重要", isOn: Binding(
                        get: { task.important },
                        set: { store.setImportant(id: task.id, important: $0) }
                    ))
                    Toggle("加入我的一天", isOn: Binding(
                        get: { task.myDayDate == DateKeys.todayKey() },
                        set: { _ in store.toggleMyDay(id: task.id) }
                    ))
                }

                Section("截止日期") {
                    dueDateButtons(task)
                    if let due = task.dueDate {
                        Text("当前：\(DateKeys.formatDueLabel(due))")
                            .font(DS.Fonts.caption)
                            .foregroundStyle(DS.Colors.textSecondary)
                    }
                }

                Section("重复") {
                    Picker("重复规则", selection: Binding(
                        get: { RecurrenceRules.option(for: task.recurrence) },
                        set: { store.setRecurrence(id: task.id, option: $0) }
                    )) {
                        ForEach(RecurrenceRules.options, id: \.value) { option in
                            Text(option.label).tag(option.value)
                        }
                    }
                    Text("重复规则只存 JSON，完成时由本机计算下一次日期")
                        .font(DS.Fonts.caption)
                        .foregroundStyle(DS.Colors.textMuted)
                }

                Section("所属清单") {
                    Text(store.listName(task.listId) ?? "未知清单")
                        .font(DS.Fonts.body)
                        .foregroundStyle(DS.Colors.textSecondary)
                }

                Section {
                    Button("删除任务", role: .destructive) {
                        store.deleteTask(id: task.id)
                        dismiss()
                    }
                    .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                }
            } else {
                Text("任务已删除")
                    .font(DS.Fonts.body)
                    .foregroundStyle(DS.Colors.textMuted)
            }
        }
        .scrollContentBackground(.hidden)
        .background(DS.Colors.bgBase)
        .listRowBackground(DS.Colors.surface)
        .navigationTitle("任务详情")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            if !loaded, let task {
                title = task.title
                loaded = true
            }
            store.clearStaleMyDay()
        }
        .onDisappear {
            if let task, title.trimmingCharacters(in: .whitespacesAndNewlines) != task.title {
                store.setTitle(id: task.id, title: title)
            }
        }
    }

    @ViewBuilder
    private func dueDateButtons(_ task: TodoTask) -> some View {
        let today = DateKeys.todayKey()
        let options: [(label: String, key: String?)] = [
            ("今天", today),
            ("明天", DateKeys.addDays(today, 1)),
            ("下周", DateKeys.addDays(today, 7)),
            ("清除", nil),
        ]
        HStack(spacing: DS.Space.x2) {
            ForEach(options, id: \.label) { option in
                let selected = task.dueDate == option.key
                Button {
                    store.setDueDate(id: task.id, dueDate: option.key)
                } label: {
                    Text(option.label)
                        .font(DS.Fonts.caption)
                        .foregroundStyle(selected ? DS.Colors.onAccent : DS.Colors.textSecondary)
                        .padding(.horizontal, DS.Space.x3)
                        .frame(minHeight: DS.Size.hitArea)
                        .background(selected ? DS.Colors.accent : DS.Colors.surfaceSubtle)
                        .clipShape(Capsule())
                }
                .buttonStyle(.plain)
            }
        }
    }
}

#Preview {
    NavigationStack {
        TaskDetailView(taskID: "task_a").environmentObject(AppStore())
    }
}
