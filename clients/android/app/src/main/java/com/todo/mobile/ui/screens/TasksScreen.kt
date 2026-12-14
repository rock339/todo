package com.todo.mobile.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.RadioButtonUnchecked
import androidx.compose.material.icons.outlined.StarBorder
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.todo.mobile.data.AppState
import com.todo.mobile.data.RecurrenceRules
import com.todo.mobile.data.TodoTask
import com.todo.mobile.data.formatDueLabel
import com.todo.mobile.data.isOverdue
import com.todo.mobile.data.todayKey
import com.todo.mobile.ui.theme.Ds

private fun tasksFor(state: AppState, listId: String?, smart: SmartList?, today: String): List<TodoTask> {
    val base = when {
        listId != null -> state.tasks.filter { it.listId == listId }
        smart == SmartList.MyDay -> state.tasks.filter { it.myDayDate == today }
        smart == SmartList.Important -> state.tasks.filter { it.important }
        smart == SmartList.Planned -> state.tasks.filter { it.dueDate != null }
        else -> emptyList()
    }
    return base.sortedWith(
        compareBy<TodoTask> { it.completed }
            .thenBy { it.dueDate == null }
            .thenBy { it.dueDate ?: "" }
            .thenByDescending { it.createdAt },
    )
}

@Composable
fun TasksScreen(
    state: AppState,
    listId: String?,
    smart: SmartList?,
    onToggle: (String) -> Unit,
    onToggleImportant: (String) -> Unit,
    onOpenTask: (String) -> Unit,
    onAddTask: (String, String) -> Unit,
) {
    val today = todayKey()
    val tasks = tasksFor(state, listId, smart, today)

    Column(
        modifier = Modifier
            .fillMaxSize()
            .imePadding()
            .navigationBarsPadding(),
    ) {
        if (tasks.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(Ds.Space.X6),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = when {
                        listId != null -> "这个清单还没有任务，在下方输入标题即可添加"
                        smart == SmartList.MyDay -> "今天还没有安排任务，在任意清单的任务详情里加入「我的一天」"
                        smart == SmartList.Important -> "还没有标记为重要的任务"
                        else -> "还没有设置截止日期的任务"
                    },
                    style = MaterialTheme.typography.bodyMedium,
                    color = Ds.TextSecondary,
                )
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .semantics { contentDescription = "任务列表" },
                contentPadding = PaddingValues(vertical = Ds.Space.X2),
            ) {
                items(tasks, key = { it.id }) { task ->
                    TaskRow(
                        task = task,
                        today = today,
                        onToggle = { onToggle(task.id) },
                        onToggleImportant = { onToggleImportant(task.id) },
                        onClick = { onOpenTask(task.id) },
                    )
                }
            }
        }

        if (listId != null) {
            HorizontalDivider(color = Ds.Border, thickness = Ds.Size.Divider)
            AddTaskBar(onAdd = { title -> onAddTask(listId, title) })
        }
    }
}

@Composable
private fun TaskRow(
    task: TodoTask,
    today: String,
    onToggle: () -> Unit,
    onToggleImportant: () -> Unit,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Size.ListRow)
            .clickable(onClick = onClick)
            .padding(start = Ds.Space.X1, end = Ds.Space.X2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(
            onClick = onToggle,
            modifier = Modifier
                .size(Ds.Size.HitArea)
                .semantics {
                    contentDescription = if (task.completed) "标记未完成：${task.title}" else "完成：${task.title}"
                },
        ) {
            Icon(
                imageVector = if (task.completed) Icons.Filled.CheckCircle else Icons.Outlined.RadioButtonUnchecked,
                contentDescription = null,
                tint = if (task.completed) Ds.Success else Ds.TextMuted,
                modifier = Modifier.size(Ds.Size.Icon),
            )
        }

        Column(
            modifier = Modifier
                .weight(1f)
                .padding(vertical = Ds.Space.X2),
            verticalArrangement = Arrangement.spacedBy(Ds.Space.X1),
        ) {
            Text(
                text = task.title,
                style = MaterialTheme.typography.bodyLarge,
                color = if (task.completed) Ds.TextMuted else Ds.TextPrimary,
                textDecoration = if (task.completed) TextDecoration.LineThrough else null,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            val meta = buildList {
                task.dueDate?.let { due ->
                    add(
                        DueMeta(
                            text = formatDueLabel(due, today),
                            overdue = !task.completed && isOverdue(due),
                        ),
                    )
                }
                task.recurrence?.let { add(DueMeta(RecurrenceRules.label(it), false)) }
                if (task.myDayDate == today) add(DueMeta("我的一天", false))
            }
            if (meta.isNotEmpty()) {
                Row(horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2)) {
                    meta.forEach { entry ->
                        Text(
                            text = entry.text,
                            style = MaterialTheme.typography.bodySmall,
                            color = if (entry.overdue) Ds.Danger else Ds.TextSecondary,
                        )
                    }
                }
            }
        }

        IconButton(
            onClick = onToggleImportant,
            modifier = Modifier
                .size(Ds.Size.HitArea)
                .semantics { contentDescription = if (task.important) "取消重要：${task.title}" else "标记重要：${task.title}" },
        ) {
            Icon(
                imageVector = if (task.important) Icons.Filled.Star else Icons.Outlined.StarBorder,
                contentDescription = null,
                tint = if (task.important) Ds.Warning else Ds.TextMuted,
                modifier = Modifier.size(Ds.Size.Icon),
            )
        }
    }
}

private data class DueMeta(val text: String, val overdue: Boolean)

@Composable
private fun AddTaskBar(onAdd: (String) -> Unit) {
    var draft by rememberSaveable { mutableStateOf("") }
    Surface(color = Ds.Surface) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Ds.Space.X3, vertical = Ds.Space.X2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
        ) {
            OutlinedTextField(
                value = draft,
                onValueChange = { draft = it },
                modifier = Modifier.weight(1f),
                placeholder = { Text("添加任务") },
                singleLine = true,
            )
            IconButton(
                onClick = {
                    val title = draft.trim()
                    if (title.isNotEmpty()) {
                        onAdd(title)
                        draft = ""
                    }
                },
                enabled = draft.isNotBlank(),
                modifier = Modifier
                    .size(Ds.Size.HitArea)
                    .clip(CircleShape)
                    .background(if (draft.isBlank()) Ds.SurfaceSubtle else Ds.AccentSoft),
            ) {
                Icon(
                    Icons.Outlined.Add,
                    contentDescription = "添加任务",
                    tint = if (draft.isBlank()) Ds.TextMuted else Ds.Accent,
                )
            }
        }
    }
}
