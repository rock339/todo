package com.todo.mobile.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.todo.mobile.data.RecurrenceRules
import com.todo.mobile.data.TodoTask
import com.todo.mobile.data.addDays
import com.todo.mobile.data.formatDueLabel
import com.todo.mobile.data.todayKey
import com.todo.mobile.ui.theme.Ds

/** 任务详情：编辑标题、重要、截止日期、重复规则、我的一天，并可删除任务。 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TaskDetailSheet(
    task: TodoTask,
    listName: String?,
    onDismiss: () -> Unit,
    onRename: (String) -> Unit,
    onToggleImportant: (Boolean) -> Unit,
    onSetDueDate: (String?) -> Unit,
    onToggleMyDay: () -> Unit,
    onSetRecurrence: (String) -> Unit,
    onDelete: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val today = todayKey()
    var title by remember(task.id) { mutableStateOf(task.title) }
    val recurrenceOption = RecurrenceRules.optionOf(task.recurrence)

    fun commitTitle() {
        if (title.trim() != task.title) onRename(title)
    }

    ModalBottomSheet(
        onDismissRequest = {
            commitTitle()
            onDismiss()
        },
        sheetState = sheetState,
        containerColor = Ds.Surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = Ds.Space.X4)
                .padding(bottom = Ds.Space.X6),
            verticalArrangement = Arrangement.spacedBy(Ds.Space.X3),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = "任务详情",
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.titleLarge,
                    color = Ds.TextPrimary,
                )
                IconButton(onClick = {
                    commitTitle()
                    onDismiss()
                }) {
                    Icon(
                        Icons.Filled.Check,
                        contentDescription = "保存并关闭",
                        tint = Ds.Accent,
                    )
                }
            }

            OutlinedTextField(
                value = title,
                onValueChange = { title = it },
                label = { Text("标题") },
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "任务标题输入框" },
                singleLine = false,
                maxLines = 3,
            )

            if (listName != null) {
                DetailMeta(label = "所属清单", value = listName)
            }

            SwitchRow(
                label = "标记为重要",
                checked = task.important,
                onCheckedChange = onToggleImportant,
            )
            SwitchRow(
                label = "加入我的一天",
                checked = task.myDayDate == today,
                onCheckedChange = { onToggleMyDay() },
            )

            Column(verticalArrangement = Arrangement.spacedBy(Ds.Space.X2)) {
                Text(
                    text = "截止日期",
                    style = MaterialTheme.typography.labelSmall,
                    color = Ds.TextMuted,
                    fontWeight = FontWeight.Medium,
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
                ) {
                    val options = listOf(
                        "今天" to today,
                        "明天" to addDays(today, 1),
                        "下周" to addDays(today, 7),
                    )
                    options.forEach { (label, key) ->
                        FilterChip(
                            selected = task.dueDate == key,
                            onClick = { onSetDueDate(if (task.dueDate == key) null else key) },
                            label = { Text("$label ${formatDueLabel(key, today)}") },
                        )
                    }
                    FilterChip(
                        selected = task.dueDate == null,
                        onClick = { onSetDueDate(null) },
                        label = { Text("无截止日期") },
                    )
                }
            }

            Column(verticalArrangement = Arrangement.spacedBy(Ds.Space.X2)) {
                Text(
                    text = "重复",
                    style = MaterialTheme.typography.labelSmall,
                    color = Ds.TextMuted,
                    fontWeight = FontWeight.Medium,
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
                ) {
                    RecurrenceRules.OPTIONS.forEach { (value, label) ->
                        FilterChip(
                            selected = recurrenceOption == value,
                            onClick = { onSetRecurrence(value) },
                            label = { Text(label) },
                        )
                    }
                }
                Text(
                    text = "重复规则只存 JSON 规则，完成时由本机计算下一次日期",
                    style = MaterialTheme.typography.bodySmall,
                    color = Ds.TextMuted,
                )
            }

            Spacer(Modifier.height(Ds.Space.X2))
            OutlinedButton(
                onClick = {
                    onDelete()
                    onDismiss()
                },
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = Ds.Space.X12),
            ) {
                Text("删除任务", color = Ds.Danger)
            }
        }
    }
}

@Composable
private fun SwitchRow(label: String, checked: Boolean, onCheckedChange: (Boolean) -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Space.X12),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyLarge,
            color = Ds.TextPrimary,
        )
        Switch(
            checked = checked,
            onCheckedChange = onCheckedChange,
            modifier = Modifier.semantics { contentDescription = label },
        )
    }
}

@Composable
private fun DetailMeta(label: String, value: String) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Space.X8),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            modifier = Modifier.width(Ds.Space.X12 * 2),
            style = MaterialTheme.typography.bodySmall,
            color = Ds.TextMuted,
        )
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            color = Ds.TextSecondary,
        )
    }
}
