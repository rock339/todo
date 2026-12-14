package com.todo.mobile.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material.icons.outlined.WbSunny
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.todo.mobile.data.AppState
import com.todo.mobile.data.TodoList
import com.todo.mobile.data.todayKey
import com.todo.mobile.ui.theme.Ds

enum class SmartList(val id: String, val label: String) {
    MyDay("myday", "我的一天"),
    Important("important", "重要"),
    Planned("planned", "计划内");

    companion object {
        fun fromId(id: String?): SmartList? = entries.firstOrNull { it.id == id }
    }
}

private fun SmartList.icon(): ImageVector = when (this) {
    SmartList.MyDay -> Icons.Outlined.WbSunny
    SmartList.Important -> Icons.Outlined.Star
    SmartList.Planned -> Icons.Outlined.CalendarMonth
}

private fun listColor(hex: String): Color =
    runCatching { Color(android.graphics.Color.parseColor(hex)) }.getOrDefault(Ds.Accent)

@Composable
fun ListsScreen(
    state: AppState,
    onOpenSmart: (SmartList) -> Unit,
    onOpenList: (String) -> Unit,
    onAddList: (String) -> Unit,
    onRenameList: (String, String) -> Unit,
    onDeleteList: (String) -> Unit,
) {
    val today = todayKey()
    val openTasks = state.tasks.count { !it.completed }
    val myDayCount = state.tasks.count { !it.completed && it.myDayDate == today }
    val importantCount = state.tasks.count { !it.completed && it.important }
    val plannedCount = state.tasks.count { !it.completed && it.dueDate != null }

    var creating by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf<TodoList?>(null) }
    var deleting by remember { mutableStateOf<TodoList?>(null) }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .semantics { contentDescription = "清单列表" },
        contentPadding = androidx.compose.foundation.layout.PaddingValues(
            start = Ds.Space.X4,
            end = Ds.Space.X4,
            top = Ds.Space.X4,
            bottom = Ds.Space.X12,
        ),
        verticalArrangement = Arrangement.spacedBy(Ds.Space.X1),
    ) {
        item {
            SectionLabel("智能清单")
        }
        items(SmartList.entries) { smart ->
            val count = when (smart) {
                SmartList.MyDay -> myDayCount
                SmartList.Important -> importantCount
                SmartList.Planned -> plannedCount
            }
            SimpleRow(
                title = smart.label,
                count = count,
                leading = {
                    Icon(
                        imageVector = smart.icon(),
                        contentDescription = null,
                        tint = Ds.Accent,
                        modifier = Modifier.size(Ds.Size.Icon),
                    )
                },
                onClick = { onOpenSmart(smart) },
            )
        }

        item {
            Spacer(Modifier.height(Ds.Space.X6))
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SectionLabel("清单", modifier = Modifier.weight(1f))
                Text(
                    text = "${state.lists.size}",
                    style = Ds.monoStyle(12, 16),
                    color = Ds.TextMuted,
                )
            }
        }

        if (state.lists.isEmpty()) {
            item {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = Ds.Space.X8),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text(
                        text = "还没有清单",
                        style = MaterialTheme.typography.bodyLarge,
                        color = Ds.TextPrimary,
                    )
                    Spacer(Modifier.height(Ds.Space.X2))
                    Text(
                        text = "清单用来归类任务，例如「工作」「购物」",
                        style = MaterialTheme.typography.bodyMedium,
                        color = Ds.TextSecondary,
                    )
                }
            }
        }

        items(state.lists, key = { it.id }) { list ->
            val count = state.tasks.count { it.listId == list.id && !it.completed }
            var menuOpen by remember { mutableStateOf(false) }
            SimpleRow(
                title = list.name,
                count = count,
                leading = {
                    Box(
                        modifier = Modifier
                            .size(Ds.Space.X3)
                            .clip(CircleShape)
                            .background(listColor(list.color)),
                    )
                },
                onClick = { onOpenList(list.id) },
                trailing = {
                    Box {
                        IconButton(onClick = { menuOpen = true }) {
                            Icon(
                                Icons.Outlined.MoreVert,
                                contentDescription = "更多操作：${list.name}",
                                tint = Ds.TextMuted,
                            )
                        }
                        DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                            DropdownMenuItem(
                                text = { Text("重命名") },
                                onClick = {
                                    menuOpen = false
                                    renaming = list
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("删除", color = Ds.Danger) },
                                onClick = {
                                    menuOpen = false
                                    deleting = list
                                },
                            )
                        }
                    }
                },
            )
        }

        item {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = Ds.Size.HitArea)
                    .clip(MaterialTheme.shapes.small)
                    .clickable { creating = true }
                    .padding(horizontal = Ds.Space.X3),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Ds.Space.X3),
            ) {
                Icon(Icons.Outlined.Add, contentDescription = null, tint = Ds.Accent)
                Text("新建清单", color = Ds.Accent, style = MaterialTheme.typography.bodyLarge)
            }
        }

        item {
            Spacer(Modifier.height(Ds.Space.X6))
            Text(
                text = "共 ${state.tasks.size} 个任务，其中 $openTasks 个未完成",
                style = MaterialTheme.typography.bodySmall,
                color = Ds.TextMuted,
            )
        }
    }

    if (creating) {
        NameDialog(
            title = "新建清单",
            initial = "",
            confirmLabel = "创建",
            onDismiss = { creating = false },
            onConfirm = { name ->
                creating = false
                onAddList(name)
            },
        )
    }

    renaming?.let { target ->
        NameDialog(
            title = "重命名清单",
            initial = target.name,
            confirmLabel = "保存",
            onDismiss = { renaming = null },
            onConfirm = { name ->
                renaming = null
                onRenameList(target.id, name)
            },
        )
    }

    deleting?.let { target ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text("删除清单「${target.name}」？") },
            text = { Text("清单内的任务会一并删除，并在其他设备同步删除。") },
            confirmButton = {
                TextButton(onClick = {
                    deleting = null
                    onDeleteList(target.id)
                }) { Text("删除", color = Ds.Danger) }
            },
            dismissButton = {
                TextButton(onClick = { deleting = null }) { Text("取消") }
            },
        )
    }
}

@Composable
private fun SectionLabel(text: String, modifier: Modifier = Modifier) {
    Text(
        text = text,
        modifier = modifier.padding(horizontal = Ds.Space.X3, vertical = Ds.Space.X2),
        style = MaterialTheme.typography.labelSmall,
        color = Ds.TextMuted,
        fontWeight = FontWeight.Medium,
    )
}

@Composable
private fun SimpleRow(
    title: String,
    count: Int,
    leading: @Composable () -> Unit,
    onClick: () -> Unit,
    trailing: @Composable (() -> Unit)? = null,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Size.ListRow)
            .clip(MaterialTheme.shapes.small)
            .clickable(onClick = onClick)
            .padding(horizontal = Ds.Space.X3, vertical = Ds.Space.X2)
            .semantics { contentDescription = "$title，$count 个未完成" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Ds.Space.X3),
    ) {
        Box(modifier = Modifier.size(Ds.Size.Icon), contentAlignment = Alignment.Center) {
            leading()
        }
        Text(
            text = title,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyLarge,
            color = Ds.TextPrimary,
        )
        Text(
            text = "$count",
            style = Ds.monoStyle(12, 16),
            color = Ds.TextMuted,
        )
        trailing?.invoke()
    }
}

@Composable
private fun NameDialog(
    title: String,
    initial: String,
    confirmLabel: String,
    onDismiss: () -> Unit,
    onConfirm: (String) -> Unit,
) {
    var value by remember { mutableStateOf(initial) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            OutlinedTextField(
                value = value,
                onValueChange = { value = it },
                label = { Text("名称") },
                singleLine = true,
            )
        },
        confirmButton = {
            TextButton(
                onClick = { if (value.isNotBlank()) onConfirm(value.trim()) },
                enabled = value.isNotBlank(),
            ) { Text(confirmLabel) }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消") }
        },
    )
}
