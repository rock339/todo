package com.todo.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.todo.mobile.MainViewModel
import com.todo.mobile.ui.screens.AuthScreen
import com.todo.mobile.ui.screens.ListsScreen
import com.todo.mobile.ui.screens.SmartList
import com.todo.mobile.ui.screens.TasksScreen
import com.todo.mobile.ui.theme.Ds
import com.todo.mobile.ui.theme.TodoTheme

@Composable
fun TodoApp(viewModel: MainViewModel) {
    val state by viewModel.state.collectAsState()
    val sync by viewModel.sync.collectAsState()
    val online by viewModel.online.collectAsState()
    val authBusy by viewModel.authBusy.collectAsState()
    val authError by viewModel.authError.collectAsState()
    val accountSessions by viewModel.accountSessions.collectAsState()
    val accountBusy by viewModel.accountBusy.collectAsState()
    val accountMessage by viewModel.accountMessage.collectAsState()
    val accountError by viewModel.accountError.collectAsState()

    TodoTheme {
        if (state.session == null && !state.offlineMode) {
            AuthScreen(
                busy = authBusy,
                error = authError,
                onLogin = viewModel::login,
                onRegister = viewModel::register,
                onContinueOffline = viewModel::continueOffline,
            )
            return@TodoTheme
        }

        var selectedListId by rememberSaveable { mutableStateOf<String?>(null) }
        var selectedSmartId by rememberSaveable { mutableStateOf<String?>(null) }
        var detailTaskId by rememberSaveable { mutableStateOf<String?>(null) }
        var showSyncSheet by remember { mutableStateOf(false) }
        var showAccount by rememberSaveable { mutableStateOf(false) }

        LaunchedEffect(showAccount) {
            if (showAccount) viewModel.refreshSessions()
        }

        val activeSession = state.session
        if (showAccount && activeSession != null) {
            AccountScreen(
                email = activeSession.email,
                role = activeSession.role,
                pendingCount = state.pending.size,
                lastSyncAt = sync.lastSyncAt ?: state.lastSyncAt,
                sessions = accountSessions,
                busy = accountBusy,
                message = accountMessage,
                error = accountError,
                onBack = {
                    showAccount = false
                    viewModel.clearAccountFeedback()
                },
                onRefresh = viewModel::refreshSessions,
                onChangePassword = viewModel::changePassword,
                onRevoke = viewModel::revokeSession,
                onRevokeOthers = viewModel::revokeOtherSessions,
                onLogout = {
                    showAccount = false
                    viewModel.logout()
                },
            )
            return@TodoTheme
        }

        val selectedList = state.lists.firstOrNull { it.id == selectedListId }
        val selectedSmart = SmartList.fromId(selectedSmartId)
        val detailTask = state.tasks.firstOrNull { it.id == detailTaskId }
        val phase = deriveSyncPhase(state, sync, online)

        // 当前清单被删除或远端墓碑同步后，自动回到清单页。
        LaunchedEffect(state.lists, selectedListId) {
            if (selectedListId != null && state.lists.none { it.id == selectedListId }) {
                selectedListId = null
            }
        }

        Scaffold(
            containerColor = Ds.BgBase,
            topBar = {
                AppTopBar(
                    title = when {
                        selectedSmart != null -> selectedSmart.label
                        selectedList != null -> selectedList.name
                        else -> "待办"
                    },
                    showBack = selectedList != null || selectedSmart != null,
                    phase = phase,
                    onBack = {
                        selectedListId = null
                        selectedSmartId = null
                    },
                    onSyncClick = { showSyncSheet = true },
                )
            },
        ) { padding ->
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding),
            ) {
                when {
                    selectedSmart != null || selectedList != null -> TasksScreen(
                        state = state,
                        listId = selectedList?.id,
                        smart = selectedSmart,
                        onToggle = viewModel::toggleTask,
                        onToggleImportant = { id ->
                            val task = state.tasks.firstOrNull { it.id == id }
                            if (task != null) viewModel.setImportant(id, !task.important)
                        },
                        onOpenTask = { id -> detailTaskId = id },
                        onAddTask = viewModel::addTask,
                    )

                    else -> ListsScreen(
                        state = state,
                        onOpenSmart = { smart ->
                            selectedListId = null
                            selectedSmartId = smart.id
                        },
                        onOpenList = { id ->
                            selectedSmartId = null
                            selectedListId = id
                        },
                        onAddList = viewModel::addList,
                        onRenameList = viewModel::renameList,
                        onDeleteList = viewModel::deleteList,
                    )
                }
            }
        }

        if (detailTask != null) {
            TaskDetailSheet(
                task = detailTask,
                listName = state.lists.firstOrNull { it.id == detailTask.listId }?.name,
                onDismiss = { detailTaskId = null },
                onRename = { title -> viewModel.renameTask(detailTask.id, title) },
                onToggleImportant = { important -> viewModel.setImportant(detailTask.id, important) },
                onSetDueDate = { date -> viewModel.setDueDate(detailTask.id, date) },
                onToggleMyDay = { viewModel.toggleMyDay(detailTask.id) },
                onSetRecurrence = { option -> viewModel.setRecurrence(detailTask.id, option) },
                onDelete = { viewModel.deleteTask(detailTask.id) },
            )
        }

        if (showSyncSheet) {
            SyncSheet(
                state = state,
                sync = sync,
                phase = phase,
                onDismiss = { showSyncSheet = false },
                onSyncNow = {
                    showSyncSheet = false
                    viewModel.syncNow()
                },
                onLogout = {
                    showSyncSheet = false
                    viewModel.logout()
                },
                onGoToAuth = {
                    showSyncSheet = false
                    viewModel.goToAuth()
                },
                onOpenAccount = {
                    showSyncSheet = false
                    showAccount = true
                },
            )
        }
    }
}

@Composable
private fun AppTopBar(
    title: String,
    showBack: Boolean,
    phase: SyncPhase,
    onBack: () -> Unit,
    onSyncClick: () -> Unit,
) {
    Surface(color = Ds.Surface) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .height(Ds.Size.ListRow + Ds.Space.X4)
                    .padding(start = Ds.Space.X1, end = Ds.Space.X4),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
            ) {
                if (showBack) {
                    IconButton(onClick = onBack, modifier = Modifier.size(Ds.Size.HitArea)) {
                        Icon(
                            Icons.AutoMirrored.Outlined.ArrowBack,
                            contentDescription = "返回清单",
                            tint = Ds.TextPrimary,
                        )
                    }
                }
                Text(
                    text = title,
                    modifier = Modifier
                        .weight(1f)
                        .padding(start = if (showBack) Ds.Space.X1 else Ds.Space.X3),
                    style = MaterialTheme.typography.titleLarge,
                    color = Ds.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                SyncStatusChip(
                    phase = phase,
                    modifier = Modifier.clickable(onClick = onSyncClick),
                )
            }
            HorizontalDivider(color = Ds.Border, thickness = Ds.Size.Divider)
        }
    }
}
