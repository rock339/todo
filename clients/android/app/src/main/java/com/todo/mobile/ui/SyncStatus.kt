package com.todo.mobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.todo.mobile.data.AppState
import com.todo.mobile.data.SyncUiState
import com.todo.mobile.ui.theme.Ds

/** 与 src/useSync.ts 的 SyncStatus 一致的状态集合。 */
enum class SyncPhase(val label: String) {
    SignedOut("未登录"),
    Offline("离线"),
    Syncing("同步中"),
    Error("同步失败"),
    Pending("待同步"),
    Synced("已同步"),
}

fun deriveSyncPhase(state: AppState, sync: SyncUiState, online: Boolean): SyncPhase = when {
    state.session == null -> SyncPhase.SignedOut
    !online -> SyncPhase.Offline
    sync.syncing -> SyncPhase.Syncing
    sync.error != null -> SyncPhase.Error
    state.pending.isNotEmpty() -> SyncPhase.Pending
    else -> SyncPhase.Synced
}

private fun SyncPhase.color(): Color = when (this) {
    SyncPhase.Synced -> Ds.Success
    SyncPhase.Pending -> Ds.Warning
    SyncPhase.Syncing -> Ds.Accent
    SyncPhase.Error -> Ds.Danger
    SyncPhase.Offline, SyncPhase.SignedOut -> Ds.TextMuted
}

@Composable
fun SyncStatusChip(phase: SyncPhase, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier
            .clip(CircleShape)
            .background(Ds.SurfaceSubtle)
            .padding(horizontal = Ds.Space.X3, vertical = Ds.Space.X1)
            .semantics { contentDescription = "同步状态：${phase.label}" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
    ) {
        Row(
            modifier = Modifier
                .size(8.dp)
                .clip(CircleShape)
                .background(phase.color()),
        ) {}
        Text(
            text = phase.label,
            color = Ds.TextSecondary,
            fontSize = 12.sp,
            lineHeight = 16.sp,
            fontWeight = FontWeight.Medium,
        )
    }
}

fun formatLastSync(timestamp: Long?): String {
    if (timestamp == null) return "尚未同步"
    val time = java.time.Instant.ofEpochMilli(timestamp).atZone(java.time.ZoneId.systemDefault()).toLocalTime()
    return "上次同步 ${String.format("%02d:%02d", time.hour, time.minute)}"
}
