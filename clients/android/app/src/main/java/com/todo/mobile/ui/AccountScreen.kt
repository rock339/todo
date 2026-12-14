package com.todo.mobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.todo.mobile.data.SessionInfo
import com.todo.mobile.ui.theme.Ds

/** 账户与安全：账号信息、修改密码、登录设备与退出登录。 */
@Composable
fun AccountScreen(
    email: String,
    role: String,
    pendingCount: Int,
    lastSyncAt: Long?,
    sessions: List<SessionInfo>,
    busy: Boolean,
    message: String?,
    error: String?,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onChangePassword: (String, String) -> Unit,
    onRevoke: (String) -> Unit,
    onRevokeOthers: () -> Unit,
    onLogout: () -> Unit,
) {
    Scaffold(
        containerColor = Ds.BgBase,
        topBar = {
            Surface(color = Ds.Surface) {
                Column {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .statusBarsPadding()
                            .height(Ds.Size.ListRow + Ds.Space.X4)
                            .padding(start = Ds.Space.X1, end = Ds.Space.X4),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(onClick = onBack, modifier = Modifier.size(Ds.Size.HitArea)) {
                            Icon(
                                Icons.AutoMirrored.Outlined.ArrowBack,
                                contentDescription = "返回待办",
                                tint = Ds.TextPrimary,
                            )
                        }
                        Text(
                            text = "账户与安全",
                            style = MaterialTheme.typography.titleLarge,
                            color = Ds.TextPrimary,
                        )
                    }
                    HorizontalDivider(color = Ds.Border, thickness = Ds.Size.Divider)
                }
            }
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Ds.Space.X4, vertical = Ds.Space.X4),
            verticalArrangement = Arrangement.spacedBy(Ds.Space.X4),
        ) {
            SectionCard {
                Text("账号", style = MaterialTheme.typography.titleMedium, color = Ds.TextPrimary)
                AccountRow("邮箱", email)
                AccountRow("角色", if (role == "admin") "管理员" else "用户")
                AccountRow("待同步", "$pendingCount 项")
                AccountRow("上次同步", formatLastSync(lastSyncAt))
            }

            PasswordSection(busy = busy, onChangePassword = onChangePassword)

            SectionCard {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = "登录设备",
                        modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.titleMedium,
                        color = Ds.TextPrimary,
                    )
                    TextButton(onClick = onRefresh, enabled = !busy) { Text("刷新") }
                }
                if (sessions.isEmpty()) {
                    Text(
                        text = "暂无活跃会话",
                        style = MaterialTheme.typography.bodySmall,
                        color = Ds.TextMuted,
                    )
                }
                sessions.forEach { session ->
                    SessionRow(session = session, busy = busy, onRevoke = onRevoke)
                }
                OutlinedButton(
                    onClick = onRevokeOthers,
                    enabled = !busy && sessions.any { !it.current },
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = Ds.Space.X12),
                ) {
                    Text("退出其他设备")
                }
            }

            if (message != null) {
                Text(message, style = MaterialTheme.typography.bodySmall, color = Ds.Success)
            }
            if (error != null) {
                Text(error, style = MaterialTheme.typography.bodySmall, color = Ds.Danger)
            }

            Spacer(Modifier.height(Ds.Space.X2))
            OutlinedButton(
                onClick = onLogout,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = Ds.Space.X12),
            ) {
                Text("退出登录", color = Ds.Danger)
            }
            Spacer(Modifier.height(Ds.Space.X6))
        }
    }
}

@Composable
private fun SectionCard(content: @Composable () -> Unit) {
    Surface(
        color = Ds.Surface,
        shape = MaterialTheme.shapes.medium,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(Ds.Space.X4),
            verticalArrangement = Arrangement.spacedBy(Ds.Space.X2),
        ) {
            content()
        }
    }
}

@Composable
private fun AccountRow(label: String, value: String) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Space.X8),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodySmall,
            color = Ds.TextMuted,
        )
        Text(value, style = MaterialTheme.typography.bodyMedium, color = Ds.TextPrimary)
    }
}

@Composable
private fun PasswordSection(busy: Boolean, onChangePassword: (String, String) -> Unit) {
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    val canSubmit = !busy && current.isNotEmpty() && next.length >= 8

    SectionCard {
        Text("修改密码", style = MaterialTheme.typography.titleMedium, color = Ds.TextPrimary)
        Text(
            text = "修改成功后其他设备会自动退出登录。",
            style = MaterialTheme.typography.bodySmall,
            color = Ds.TextMuted,
        )
        OutlinedTextField(
            value = current,
            onValueChange = { current = it },
            label = { Text("当前密码") },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            modifier = Modifier.fillMaxWidth(),
        )
        OutlinedTextField(
            value = next,
            onValueChange = { next = it },
            label = { Text("新密码（至少 8 位）") },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            modifier = Modifier.fillMaxWidth(),
        )
        Button(
            onClick = {
                onChangePassword(current, next)
                current = ""
                next = ""
            },
            enabled = canSubmit,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = Ds.Space.X12),
        ) {
            Text(if (busy) "提交中…" else "更新密码")
        }
    }
}

@Composable
private fun SessionRow(session: SessionInfo, busy: Boolean, onRevoke: (String) -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = Ds.Space.X12)
            .semantics { contentDescription = "设备 ${deviceLabel(session.userAgent)}" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Ds.Space.X2),
    ) {
        Icon(
            Icons.Outlined.Devices,
            contentDescription = null,
            tint = Ds.TextMuted,
            modifier = Modifier.size(Ds.Size.Icon),
        )
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = deviceLabel(session.userAgent) + if (session.current) " · 当前设备" else "",
                style = MaterialTheme.typography.bodyMedium,
                color = Ds.TextPrimary,
            )
            Text(
                text = "${session.ip.ifBlank { "未知 IP" }} · ${formatLastSync(session.lastSeenAt)}",
                style = MaterialTheme.typography.bodySmall,
                color = Ds.TextMuted,
            )
        }
        if (!session.current) {
            TextButton(onClick = { onRevoke(session.id) }, enabled = !busy) {
                Text("吊销", color = Ds.Danger)
            }
        }
    }
}

private fun deviceLabel(userAgent: String): String {
    val ua = userAgent.lowercase()
    return when {
        ua.isBlank() -> "未知设备"
        "iphone" in ua -> "iPhone"
        "ipad" in ua -> "iPad"
        "android" in ua -> "Android"
        "mac os" in ua || "macintosh" in ua -> "Mac"
        "windows" in ua -> "Windows"
        "linux" in ua -> "Linux"
        else -> "浏览器"
    }
}
