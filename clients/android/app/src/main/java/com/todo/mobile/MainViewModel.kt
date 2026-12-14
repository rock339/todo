package com.todo.mobile

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.todo.mobile.data.AppState
import com.todo.mobile.data.SessionInfo
import com.todo.mobile.data.SyncUiState
import com.todo.mobile.data.TodoRepository
import com.todo.mobile.work.SyncScheduler
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

class MainViewModel(application: Application) : AndroidViewModel(application) {

    private val repository: TodoRepository = (application as TodoApplication).repository

    val state: StateFlow<AppState> = repository.state
    val sync: StateFlow<SyncUiState> = repository.sync
    val online: StateFlow<Boolean> = repository.online

    private val _authBusy = MutableStateFlow(false)
    val authBusy: StateFlow<Boolean> = _authBusy.asStateFlow()

    private val _authError = MutableStateFlow<String?>(null)
    val authError: StateFlow<String?> = _authError.asStateFlow()

    private val _accountSessions = MutableStateFlow<List<SessionInfo>>(emptyList())
    val accountSessions: StateFlow<List<SessionInfo>> = _accountSessions.asStateFlow()

    private val _accountBusy = MutableStateFlow(false)
    val accountBusy: StateFlow<Boolean> = _accountBusy.asStateFlow()

    private val _accountMessage = MutableStateFlow<String?>(null)
    val accountMessage: StateFlow<String?> = _accountMessage.asStateFlow()

    private val _accountError = MutableStateFlow<String?>(null)
    val accountError: StateFlow<String?> = _accountError.asStateFlow()

    init {
        viewModelScope.launch { repository.initialize() }
    }

    /** 回到前台时：清理过期的「我的一天」并补一次同步。 */
    fun onForeground() {
        viewModelScope.launch {
            repository.clearStaleMyDay()
            repository.syncNow()
        }
    }

    fun login(email: String, password: String) = authenticate(email, password, register = false)

    fun register(email: String, password: String) = authenticate(email, password, register = true)

    private fun authenticate(email: String, password: String, register: Boolean) {
        if (_authBusy.value) return
        viewModelScope.launch {
            _authBusy.value = true
            _authError.value = null
            val result = if (register) repository.register(email, password) else repository.login(email, password)
            _authBusy.value = false
            if (!result.ok) {
                _authError.value = result.message
            } else {
                SyncScheduler.enqueueImmediate(getApplication())
            }
        }
    }

    fun continueOffline() {
        viewModelScope.launch { repository.continueOffline() }
    }

    fun goToAuth() {
        viewModelScope.launch { repository.requestLogin() }
    }

    fun logout() {
        viewModelScope.launch { repository.logout() }
    }

    fun refreshSessions() {
        viewModelScope.launch {
            _accountBusy.value = true
            _accountError.value = null
            repository.loadSessions()
                .onSuccess { _accountSessions.value = it }
                .onFailure { _accountError.value = it.message ?: "加载登录设备失败" }
            _accountBusy.value = false
        }
    }

    fun revokeSession(id: String) {
        viewModelScope.launch {
            _accountBusy.value = true
            _accountMessage.value = null
            _accountError.value = null
            val result = repository.revokeSession(id)
            if (result.ok) {
                _accountMessage.value = result.message
                repository.loadSessions().onSuccess { _accountSessions.value = it }
            } else {
                _accountError.value = result.message
            }
            _accountBusy.value = false
        }
    }

    fun revokeOtherSessions() {
        viewModelScope.launch {
            _accountBusy.value = true
            _accountMessage.value = null
            _accountError.value = null
            val result = repository.revokeOtherSessions()
            if (result.ok) {
                _accountMessage.value = result.message
                repository.loadSessions().onSuccess { _accountSessions.value = it }
            } else {
                _accountError.value = result.message
            }
            _accountBusy.value = false
        }
    }

    fun changePassword(currentPassword: String, newPassword: String) {
        viewModelScope.launch {
            _accountBusy.value = true
            _accountMessage.value = null
            _accountError.value = null
            val result = repository.changePassword(currentPassword, newPassword)
            if (result.ok) {
                _accountMessage.value = result.message
                repository.loadSessions().onSuccess { _accountSessions.value = it }
            } else {
                _accountError.value = result.message
            }
            _accountBusy.value = false
        }
    }

    fun clearAccountFeedback() {
        _accountMessage.value = null
        _accountError.value = null
    }

    fun clearAuthError() {
        _authError.value = null
    }

    fun syncNow() {
        viewModelScope.launch { repository.syncNow() }
    }

    fun addList(name: String) = mutateAndSync { repository.addList(name) }

    fun renameList(id: String, name: String) = mutateAndSync { repository.renameList(id, name) }

    fun deleteList(id: String) = mutateAndSync { repository.deleteList(id) }

    fun addTask(listId: String, title: String) = mutateAndSync { repository.addTask(listId, title) }

    fun toggleTask(id: String) = mutateAndSync { repository.toggleTask(id) }

    fun deleteTask(id: String) = mutateAndSync { repository.deleteTask(id) }

    fun renameTask(id: String, title: String) = mutateAndSync { repository.setTitle(id, title) }

    fun setImportant(id: String, important: Boolean) =
        mutateAndSync { repository.setImportant(id, important) }

    fun setDueDate(id: String, dueDate: String?) =
        mutateAndSync { repository.setDueDate(id, dueDate) }

    fun setRecurrence(id: String, option: String) =
        mutateAndSync { repository.setRecurrence(id, option) }

    fun toggleMyDay(id: String) = mutateAndSync { repository.toggleMyDay(id) }

    /** 先落本地再尝试同步；离线或未登录时 syncNow 会安全返回。 */
    private fun mutateAndSync(block: suspend () -> Unit) {
        viewModelScope.launch {
            block()
            repository.syncNow()
        }
    }
}
