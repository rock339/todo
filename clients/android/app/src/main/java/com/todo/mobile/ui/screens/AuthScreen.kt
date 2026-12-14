package com.todo.mobile.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.todo.mobile.ui.theme.Ds

/** 登录/注册页；也提供「先离线使用」入口，保持与 Web 端一致的离线优先体验。 */
@Composable
fun AuthScreen(
    busy: Boolean,
    error: String?,
    onLogin: (String, String) -> Unit,
    onRegister: (String, String) -> Unit,
    onContinueOffline: () -> Unit,
) {
    var registerMode by remember { mutableStateOf(false) }
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }

    Surface(modifier = Modifier.fillMaxSize(), color = Ds.BgBase) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Ds.Space.X4, vertical = Ds.Space.X12),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(
                text = "待办",
                style = MaterialTheme.typography.displaySmall,
                color = Ds.TextPrimary,
            )
            Spacer(Modifier.height(Ds.Space.X2))
            Text(
                text = "离线优先，登录后多设备增量同步",
                style = MaterialTheme.typography.bodyMedium,
                color = Ds.TextSecondary,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(Ds.Space.X8))

            OutlinedTextField(
                value = email,
                onValueChange = { email = it },
                label = { Text("邮箱") },
                singleLine = true,
                enabled = !busy,
                modifier = Modifier
                    .fillMaxWidth()
                    .testTag("auth-email"),
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Email,
                    imeAction = ImeAction.Next,
                ),
            )
            Spacer(Modifier.height(Ds.Space.X3))
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = { Text("密码（至少 8 位）") },
                singleLine = true,
                enabled = !busy,
                modifier = Modifier
                    .fillMaxWidth()
                    .testTag("auth-password"),
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Password,
                    imeAction = ImeAction.Done,
                ),
            )

            if (error != null) {
                Spacer(Modifier.height(Ds.Space.X3))
                Text(
                    text = error,
                    color = Ds.Danger,
                    fontSize = 12.sp,
                    lineHeight = 16.sp,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            Spacer(Modifier.height(Ds.Space.X6))
            Button(
                onClick = {
                    if (registerMode) onRegister(email, password) else onLogin(email, password)
                },
                enabled = !busy,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(Ds.Space.X12)
                    .testTag("auth-submit"),
            ) {
                if (busy) {
                    CircularProgressIndicator(
                        modifier = Modifier.height(Ds.Space.X6),
                        strokeWidth = 2.dp,
                        color = Ds.OnAccent,
                    )
                } else {
                    Text(if (registerMode) "注册并登录" else "登录")
                }
            }
            Spacer(Modifier.height(Ds.Space.X2))
            TextButton(onClick = { registerMode = !registerMode }, enabled = !busy) {
                Text(if (registerMode) "已有账号？去登录" else "没有账号？注册一个")
            }
            Spacer(Modifier.height(Ds.Space.X6))
            OutlinedButton(
                onClick = onContinueOffline,
                enabled = !busy,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(Ds.Space.X12),
            ) {
                Text("先离线使用")
            }
        }
    }
}
