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

    fun load(): AppState {
        if (!file.exists()) return AppState.EMPTY
        return runCatching {
            JsonCodec.json.decodeFromString(AppState.serializer(), file.readText())
        }.getOrElse { AppState.EMPTY }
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
