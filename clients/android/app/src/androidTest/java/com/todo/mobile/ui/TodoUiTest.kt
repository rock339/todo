package com.todo.mobile.ui

import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.todo.mobile.data.AppState
import com.todo.mobile.data.SessionInfo
import com.todo.mobile.data.TodoList
import com.todo.mobile.data.TodoTask
import com.todo.mobile.data.todayKey
import com.todo.mobile.ui.screens.AuthScreen
import com.todo.mobile.ui.screens.ListsScreen
import com.todo.mobile.ui.screens.SmartList
import com.todo.mobile.ui.screens.TasksScreen
import com.todo.mobile.ui.theme.TodoTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Compose UI 测试：登录、清单展示、完成任务。
 * 运行方式：连接模拟器/真机后执行 ./gradlew connectedDebugAndroidTest。
 */
@RunWith(AndroidJUnit4::class)
class TodoUiTest {

    @get:Rule
    val compose = createComposeRule()

    private val sampleList = TodoList(
        id = "list_a",
        name = "工作",
        color = "#2564cf",
        createdAt = 1,
        updatedAt = 1,
    )

    private val sampleTask = TodoTask(
        id = "task_a",
        listId = "list_a",
        title = "写周报",
        createdAt = 2,
        updatedAt = 2,
        dueDate = todayKey(),
    )

    private fun sampleState() = AppState(
        lists = listOf(sampleList),
        tasks = listOf(sampleTask),
    )

    @Test
    fun 登录表单提交邮箱与密码() {
        var submitted: Pair<String, String>? = null
        compose.setContent {
            TodoTheme {
                AuthScreen(
                    busy = false,
                    error = null,
                    onLogin = { email, password -> submitted = email to password },
                    onRegister = { _, _ -> },
                    onContinueOffline = {},
                )
            }
        }

        compose.onNodeWithTag("auth-email").performTextInput("me@example.com")
        compose.onNodeWithTag("auth-password").performTextInput("12345678")
        compose.onNodeWithTag("auth-submit").performClick()

        assertEquals("me@example.com" to "12345678", submitted)
    }

    @Test
    fun 注册模式切换后按钮文案变化() {
        compose.setContent {
            TodoTheme {
                AuthScreen(
                    busy = false,
                    error = null,
                    onLogin = { _, _ -> },
                    onRegister = { _, _ -> },
                    onContinueOffline = {},
                )
            }
        }

        compose.onNodeWithText("没有账号？注册一个").performClick()
        compose.onNodeWithText("注册并登录").assertExists()
    }

    @Test
    fun 清单页展示智能清单与自定义清单() {
        var opened: String? = null
        compose.setContent {
            TodoTheme {
                ListsScreen(
                    state = sampleState(),
                    onOpenSmart = {},
                    onOpenList = { opened = it },
                    onAddList = {},
                    onRenameList = { _, _ -> },
                    onDeleteList = {},
                )
            }
        }

        compose.onNodeWithText("我的一天").assertExists()
        compose.onNodeWithText("工作").assertExists()
        compose.onNodeWithText("共 1 个任务，其中 1 个未完成").assertExists()

        compose.onNodeWithContentDescription("工作，1 个未完成").performClick()
        assertEquals("list_a", opened)
    }

    @Test
    fun 点击圆圈完成任务触发回调() {
        var toggled: String? = null
        compose.setContent {
            TodoTheme {
                TasksScreen(
                    state = sampleState(),
                    listId = "list_a",
                    smart = null,
                    onToggle = { toggled = it },
                    onToggleImportant = {},
                    onOpenTask = {},
                    onAddTask = { _, _ -> },
                )
            }
        }

        compose.onNodeWithText("写周报").assertExists()
        compose.onNodeWithContentDescription("完成：写周报").performClick()

        assertEquals("task_a", toggled)
    }

    @Test
    fun 点击任务标题打开详情() {
        var opened: String? = null
        compose.setContent {
            TodoTheme {
                TasksScreen(
                    state = sampleState(),
                    listId = null,
                    smart = SmartList.MyDay,
                    onToggle = {},
                    onToggleImportant = {},
                    onOpenTask = { opened = it },
                    onAddTask = { _, _ -> },
                )
            }
        }

        compose.onNodeWithText("写周报").performClick()
        assertEquals("task_a", opened)
    }

    @Test
    fun 账户页展示设备并支持吊销() {
        var revoked: String? = null
        compose.setContent {
            TodoTheme {
                AccountScreen(
                    email = "me@example.com",
                    role = "user",
                    pendingCount = 2,
                    lastSyncAt = null,
                    sessions = listOf(
                        SessionInfo(
                            id = "s-current",
                            createdAt = 1,
                            lastSeenAt = 1,
                            expiresAt = 2,
                            userAgent = "Mozilla/5.0 (Macintosh)",
                            ip = "127.0.0.1",
                            current = true,
                        ),
                        SessionInfo(
                            id = "s-other",
                            createdAt = 1,
                            lastSeenAt = 1,
                            expiresAt = 2,
                            userAgent = "Mozilla/5.0 (iPhone)",
                            ip = "10.0.0.8",
                            current = false,
                        ),
                    ),
                    busy = false,
                    message = null,
                    error = null,
                    onBack = {},
                    onRefresh = {},
                    onChangePassword = { _, _ -> },
                    onRevoke = { revoked = it },
                    onRevokeOthers = {},
                    onLogout = {},
                )
            }
        }

        compose.onNodeWithText("me@example.com").assertExists()
        compose.onNodeWithText("iPhone", substring = true).assertExists()
        compose.onNodeWithText("吊销").performClick()

        assertEquals("s-other", revoked)
    }
}
