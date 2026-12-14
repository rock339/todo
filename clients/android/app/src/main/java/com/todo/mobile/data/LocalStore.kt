package com.todo.mobile.data

import android.content.Context
import java.io.File

/**
 * 离线缓存：整个 AppState（清单/任务/墓碑/待同步队列/游标/会话）序列化成一个 JSON 文件。
 * 选择 JSON 而非 Room 的原因：数据量与 Web 的 localStorage 同阶，写入即整体替换，
 * 便于和 Web/iOS 端对照排查同步问题；代价是全量重写，未做大列表分页优化。
 */
class LocalStore(context: Context) {

    private val file = File(context.filesDir, "todo-state.json")
    private val tmp = File(context.filesDir, "todo-state.json.tmp")

    /** 上次 load() 发现数据损坏时，备份文件的文件名；null 表示没有损坏。 */
    var lastCorruptionBackup: String? = null
        private set

    fun load(): AppState {
        lastCorruptionBackup = null
        if (!file.exists()) return AppState.EMPTY
        val text = runCatching { file.readText() }.getOrNull() ?: return AppState.EMPTY
        return runCatching {
            JsonCodec.json.decodeFromString(AppState.serializer(), text)
        }.getOrElse {
            // 解析失败不能当成空数据然后被下一次保存覆盖：先留一份原件。
            val backup = File(file.parentFile, "todo-state.json.corrupt-${System.currentTimeMillis()}")
            val saved = runCatching { file.renameTo(backup) }.getOrDefault(false) ||
                runCatching { file.copyTo(backup, overwrite = true) }.isSuccess
            if (saved) lastCorruptionBackup = backup.name
            AppState.EMPTY
        }
    }

    fun save(state: AppState) {
        runCatching {
            tmp.writeText(JsonCodec.json.encodeToString(AppState.serializer(), state))
            if (!tmp.renameTo(file)) {
                file.writeText(tmp.readText())
                tmp.delete()
            }
        }
    }
}
