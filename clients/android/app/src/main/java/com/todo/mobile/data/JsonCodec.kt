package com.todo.mobile.data

import kotlinx.serialization.json.Json

/** 三端一致的 JSON 配置：忽略未知字段，null 不落盘（与 web 的可选字段语义一致）。 */
object JsonCodec {
    val json = Json {
        ignoreUnknownKeys = true
        explicitNulls = false
        encodeDefaults = true
    }
}
