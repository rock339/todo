package com.todo.mobile.data

import com.todo.mobile.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.util.concurrent.TimeUnit

/** HTTP 层错误：status 为 0 表示网络不可达，其余透传服务端状态码。 */
class ApiException(val status: Int, override val message: String) : Exception(message)

@Serializable
private data class SyncEnvelope(
    val cursor: Long,
    val batchId: String,
    val changes: SyncChanges,
)

/**
 * 同步服务客户端。只使用 server/main.go 暴露的 4 个路由：
 * /api/health、/api/auth/register、/api/auth/login、/api/sync。
 */
class ApiClient(
    baseUrl: String = BuildConfig.API_BASE_URL,
) {
    private val json = JsonCodec.json
    private val root = baseUrl.trimEnd('/')
    private val client = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .build()

    suspend fun register(email: String, password: String): Session =
        authenticate("$root/api/auth/register", email, password)

    suspend fun login(email: String, password: String): Session =
        authenticate("$root/api/auth/login", email, password)

    suspend fun sync(
        token: String,
        cursor: Long,
        batchId: String,
        changes: SyncChanges,
    ): SyncResponse {
        val payload = json.encodeToString(
            SyncEnvelope.serializer(),
            SyncEnvelope(cursor = cursor, batchId = batchId, changes = changes),
        )
        val text = post("$root/api/sync", payload, token)
        return runCatching { json.decodeFromString(SyncResponse.serializer(), text) }
            .getOrElse { throw ApiException(0, "同步响应格式不正确") }
    }

    private suspend fun authenticate(url: String, email: String, password: String): Session {
        val payload = json.encodeToString(AuthRequest.serializer(), AuthRequest(email, password))
        val text = post(url, payload, token = null)
        val parsed = runCatching { json.decodeFromString(AuthResponse.serializer(), text) }.getOrNull()
        if (parsed == null || parsed.token.isBlank()) {
            throw ApiException(0, "鉴权响应格式不正确")
        }
        return Session(token = parsed.token, email = parsed.email)
    }

    private suspend fun post(url: String, payload: String, token: String?): String =
        withContext(Dispatchers.IO) {
            val request = Request.Builder()
                .url(url)
                .post(payload.toRequestBody(JSON_MEDIA_TYPE))
                .apply { if (token != null) header("Authorization", "Bearer $token") }
                .build()

            val response = try {
                client.newCall(request).execute()
            } catch (e: IOException) {
                throw ApiException(0, "网络不可用，请检查服务器地址或网络")
            }

            response.use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    val message = runCatching {
                        json.decodeFromString(ApiErrorBody.serializer(), text).error
                    }.getOrNull().takeUnless { it.isNullOrBlank() }
                    throw ApiException(resp.code, message ?: "请求失败（${resp.code}）")
                }
                text
            }
        }

    private companion object {
        val JSON_MEDIA_TYPE = "application/json; charset=utf-8".toMediaType()
    }
}
