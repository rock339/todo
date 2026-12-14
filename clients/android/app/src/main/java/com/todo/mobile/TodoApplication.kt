package com.todo.mobile

import android.app.Application
import com.todo.mobile.data.TodoRepository
import com.todo.mobile.work.SyncScheduler

class TodoApplication : Application() {

    lateinit var repository: TodoRepository
        private set

    override fun onCreate() {
        super.onCreate()
        repository = TodoRepository(this)
        // 后台同步：WorkManager 周期任务（系统最小间隔 15 分钟），有网络时执行。
        SyncScheduler.schedulePeriodic(this)
    }
}
