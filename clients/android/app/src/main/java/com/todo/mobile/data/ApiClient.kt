package com.todo.mobile.data

import com.todo.mobile.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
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

@Serializable
data class SessionInfo(
    val id: String,
    val createdAt: Long = 0,
    val lastSeenAt: Long = 0,
    val expiresAt: Long = 0,
    val userAgent: String = "",
    val ip: String = "",
    val current: Boolean = false,
)

@Serializable
private data class SessionListResponse(val sessions: List<SessionInfo> = emptyList(), val total: Int = 0)

@Serializable
private data class ChangePasswordRequest(val currentPassword: String, val newPassword: String)

@Serializable
private data class ChangePasswordResponse(val revokedSessions: Long = 0)

@Serializable
private data class RevokedResponse(val revoked: Long = 0)

/**
 * 同步服务客户端。只使用 server 暴露的 API，不新增字段或端点。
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

    suspend fun logout(token: String) {
        send(
            Request.Builder().url("$root/api/auth/logout").post(EMPTY_BODY.toRequestBody(JSON_MEDIA_TYPE))
                .header("Authorization", "Bearer $token").build(),
        )
    }

    suspend fun changePassword(token: String, currentPassword: String, newPassword: String): Long {
        val payload = json.encodeToString(
            ChangePasswordRequest.serializer(),
            ChangePasswordRequest(currentPassword, newPassword),
        )
        val text = send(
            Request.Builder().url("$root/api/auth/password")
                .post(payload.toRequestBody(JSON_MEDIA_TYPE))
                .header("Authorization", "Bearer $token").build(),
        )
        return runCatching {
            json.decodeFromString(ChangePasswordResponse.serializer(), text).revokedSessions
        }.getOrDefault(0)
    }

    suspend fun listSessions(token: String): List<SessionInfo> {
        val text = send(
            Request.Builder().url("$root/api/sessions").get()
                .header("Authorization", "Bearer $token").build(),
        )
        return runCatching {
            json.decodeFromString(SessionListResponse.serializer(), text).sessions
        }.getOrElse { throw ApiException(0, "会话列表响应格式不正确") }
    }

    suspend fun revokeSession(token: String, sessionId: String) {
        send(
            Request.Builder().url("$root/api/sessions/$sessionId").delete()
                .header("Authorization", "Bearer $token").build(),
        )
    }

    suspend fun revokeOtherSessions(token: String): Long {
        val text = send(
            Request.Builder().url("$root/api/sessions").delete()
                .header("Authorization", "Bearer $token").build(),
        )
        return runCatching {
            json.decodeFromString(RevokedResponse.serializer(), text).revoked
        }.getOrDefault(0)
    }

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
        val text = send(
            Request.Builder().url("$root/api/sync")
                .post(payload.toRequestBody(JSON_MEDIA_TYPE))
                .header("Authorization", "Bearer $token").build(),
        )
        return runCatching { json.decodeFromString(SyncResponse.serializer(), text) }
            .getOrElse { throw ApiException(0, "同步响应格式不正确") }
    }

    private suspend fun authenticate(url: String, email: String, password: String): Session {
        val payload = json.encodeToString(AuthRequest.serializer(), AuthRequest(email, password))
        val text = send(
            Request.Builder().url(url).post(payload.toRequestBody(JSON_MEDIA_TYPE)).build(),
        )
        val parsed = runCatching { json.decodeFromString(AuthResponse.serializer(), text) }.getOrNull()
        if (parsed == null || parsed.token.isBlank()) {
            throw ApiException(0, "鉴权响应格式不正确")
        }
        return Session(token = parsed.token, email = parsed.email, role = parsed.role)
    }

    private suspend fun send(request: Request): String = withContext(Dispatchers.IO) {
        val response: Response = try {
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
        const val EMPTY_BODY = ""
    }
}
