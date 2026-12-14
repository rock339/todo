package com.todo.mobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.todo.mobile.BuildConfig
import com.todo.mobile.data.AppState
import com.todo.mobile.data.SyncUiState
import com.todo.mobile.ui.theme.Ds

/** 同步面板：展示账号、同步状态与服务器地址，提供立即同步/退出登录。 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SyncSheet(
    state: AppState,
    sync: SyncUiState,
    phase: SyncPhase,
    onDismiss: () -> Unit,
    onSyncNow: () -> Unit,
    onLogout: () -> Unit,
    onGoToAuth: () -> Unit,
    onOpenAccount: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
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
            Text(
                text = "同步",
                style = MaterialTheme.typography.titleLarge,
                color = Ds.TextPrimary,
            )

            if (state.session == null) {
                Text(
                    text = "当前为离线使用，数据只保存在本机。登录后可与其他设备增量同步。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = Ds.TextSecondary,
                )
                Spacer(Modifier.height(Ds.Space.X2))
                Button(
                    onClick = onGoToAuth,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = Ds.Space.X12),
                ) {
                    Text("登录 / 注册")
                }
            } else {
                MetaRow("账号", state.session.email)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = "状态",
                        modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.bodySmall,
                        color = Ds.TextMuted,
                    )
                    SyncStatusChip(phase = phase)
                }
                MetaRow("待同步", "${state.pending.size} 项")
                MetaRow("游标", "${state.cursor}")
                MetaRow("上次同步", formatLastSync(sync.lastSyncAt ?: state.lastSyncAt))

                if (sync.error != null) {
                    Text(
                        text = sync.error,
                        style = MaterialTheme.typography.bodySmall,
                        color = Ds.Danger,
                    )
                }

                Spacer(Modifier.height(Ds.Space.X2))
                Button(
                    onClick = onSyncNow,
                    enabled = !sync.syncing,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = Ds.Space.X12),
                ) {
                    Text(if (sync.syncing) "同步中…" else "立即同步")
                }
                OutlinedButton(
                    onClick = onOpenAccount,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = Ds.Space.X12),
                ) {
                    Text("账户与安全")
                }
                OutlinedButton(
                    onClick = onLogout,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = Ds.Space.X12),
                ) {
                    Text("退出登录")
                }
            }

            HorizontalDivider(color = Ds.Border, thickness = Ds.Size.Divider)
            Text(
                text = "服务器地址：${BuildConfig.API_BASE_URL}",
                style = Ds.monoStyle(12, 16),
                color = Ds.TextMuted,
            )
            TextButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text("关闭")
            }
        }
    }
}

@Composable
private fun MetaRow(label: String, value: String) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Space.X6),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodySmall,
            color = Ds.TextMuted,
        )
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            color = Ds.TextPrimary,
        )
    }
}
