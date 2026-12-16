# API 文档

待办同步服务的完整 HTTP API。客户端包括 Web、Android 与 iOS；同步协议（`seq` 游标、墓碑、LWW、`batchId` 幂等）的细节见 [clients/README.md](../clients/README.md)。

- Base URL：`http://<host>:8080`
- 请求与响应：`application/json; charset=utf-8`
- 请求体上限：8 MiB
- 时间：毫秒时间戳（`number`）
- CORS：默认仅同源。跨域需要在服务端用 `CORS_ALLOWED_ORIGINS` 配置白名单（逗号分隔），未命中的跨域预检返回 403；`*` 可显式放开但不建议用于生产。

## 1. 鉴权

除 `/api/health`、`/api/setup/*`、`/api/auth/register`、`/api/auth/login`、`/api/auth/forgot`、`/api/auth/verify-email` 外，所有接口都需要：

```http
Authorization: Bearer <token>
```

Token 由注册、登录或初始化返回，服务端只保存其 SHA-256。会话默认 30 天过期，可在管理后台调整（1–365 天）。

角色：

| 角色 | 权限 |
| --- | --- |
| `admin` | 全部接口，包含 `/api/admin/*` |
| `user` | 待办数据同步与自己的会话管理 |

账号被停用后：无法登录（403 `ACCOUNT_DISABLED`），已有会话立即吊销（后续请求 401）。

登录保护：

- 同一账号连续失败达到 `maxLoginAttempts`（默认 5）后锁定 `lockoutMinutes`（默认 15）分钟，返回 429 `ACCOUNT_LOCKED`。
- 同一 IP 在 5 分钟内最多 20 次失败，超出返回 429 `TOO_MANY_REQUESTS`。
- 成功登录会清零账号失败计数；管理员重置密码会同时解除锁定。
- 响应头 `Retry-After` 给出建议等待秒数。

## 2. 统一错误格式

所有错误响应都是同一结构：

```json
{ "error": "invalid cursor", "code": "INVALID_CURSOR" }
```

`error` 面向人类，`code` 面向程序，稳定不变。完整错误码：

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | `INVALID_JSON` | 请求体不是合法 JSON |
| 400 | `INVALID_EMAIL` | 邮箱格式非法 |
| 400 | `WEAK_PASSWORD` | 密码不足 8 个字符 |
| 400 | `PASSWORD_TOO_LONG` | 新密码超过 72 字节（bcrypt 上限，中文约 24 个字符） |
| 400 | `INVALID_PASSWORD` | 当前密码不正确；当前密码超过 72 字节也按此处理 |
| 400 | `INVALID_CURSOR` | 同步 cursor 为负 |
| 403 | `EMAIL_NOT_VERIFIED` | 实例要求邮箱验证，但账号尚未验证（仅影响同步等业务接口） |
| 403 | `ALREADY_VERIFIED` | 邮箱已验证，无需重发 |
| 429 | `ACCOUNT_LOCKED` | 账号因连续登录失败被锁定 |
| 429 | `TOO_MANY_REQUESTS` | 同一 IP 登录失败过于频繁 |
| 400 | `INVALID_BATCH_ID` | batchId 为空或超过 128 字符 |
| 400 | `BAD_REQUEST` | 其他参数校验失败（分页、设置等） |
| 401 | `UNAUTHORIZED` | 缺少 / 失效 / 过期的 Token |
| 403 | `FORBIDDEN` | 权限不足（例如普通用户访问管理接口） |
| 403 | `ACCOUNT_DISABLED` | 账号已停用 |
| 403 | `REGISTRATION_CLOSED` | 管理员关闭了自助注册 |
| 404 | `NOT_FOUND` | 资源不存在 |
| 405 | `METHOD_NOT_ALLOWED` | 方法不支持 |
| 409 | `EMAIL_TAKEN` | 邮箱已注册 |
| 409 | `ALREADY_INITIALIZED` | 实例已初始化，不能重复创建管理员 |
| 409 | `LAST_ADMIN` | 不能移除最后一个管理员 |
| 409 | `CANNOT_MODIFY_SELF` | 不能停用/降级/删除自己 |
| 409 | `CONFLICT` | 其他冲突（例如重复处理重置申请） |
| 500 | `INTERNAL_ERROR` | 服务端异常 |

## 3. 分页

管理后台的列表接口统一支持：

| 参数 | 默认 | 范围 |
| --- | --- | --- |
| `limit` | 20 | 1–100 |
| `offset` | 0 | ≥ 0 |

响应都带 `total`、`limit`、`offset`。参数非法返回 400 `BAD_REQUEST`。

## 4. 幂等

- `POST /api/sync` 必须携带 `batchId`（1–128 字符）。同一用户重放同一 `batchId` 时不会重复写入，但会照常返回增量，可安全重试。
- 其他接口不是幂等接口；客户端重试前应先读取最新状态（例如用户列表、设置）。

---

## 5. 初始化

### GET /api/setup/status

无需鉴权。前端据此决定是否展示初始化向导。

```json
{
  "needsSetup": true,
  "siteName": "To Do",
  "allowRegistration": true
}
```

### POST /api/setup/init

只在实例还没有任何账号时可用。创建第一个管理员，并直接返回登录会话。

```json
{
  "email": "admin@example.com",
  "password": "password123",
  "siteName": "团队待办"
}
```

成功 `201`：

```json
{
  "token": "…",
  "email": "admin@example.com",
  "role": "admin",
  "user": {
    "id": "…",
    "email": "admin@example.com",
    "role": "admin",
    "displayName": "管理员",
    "disabled": false,
    "createdAt": 1765756800000
  }
}
```

错误：400 `INVALID_EMAIL` / `WEAK_PASSWORD` / `PASSWORD_TOO_LONG`，409 `ALREADY_INITIALIZED`。

也可以通过环境变量 `TODO_ADMIN_EMAIL`、`TODO_ADMIN_PASSWORD`（可选 `TODO_SITE_NAME`）在启动时自动创建，适合容器化部署。

---

## 6. 账户

### POST /api/auth/register

```json
{ "email": "user@example.com", "password": "password123" }
```

成功 `200`：`{ token, email, role, user }`，新账号角色固定为 `user`。
注册成功后会通过 `EmailSender` 发送验证邮件；默认实现只把链接写入服务端日志（`http://<PUBLIC_BASE_URL>/verify?token=...`）。

错误：400 `INVALID_EMAIL` / `WEAK_PASSWORD` / `PASSWORD_TOO_LONG`，403 `REGISTRATION_CLOSED`，409 `EMAIL_TAKEN`，409 `SETUP_REQUIRED`（实例尚未初始化）。

### POST /api/auth/login

```json
{ "email": "user@example.com", "password": "password123" }
```

成功 `200`：`{ token, email, role, user }`。每次登录都会新建一个会话。

错误：401 `UNAUTHORIZED`，403 `ACCOUNT_DISABLED`，429 `ACCOUNT_LOCKED` / `TOO_MANY_REQUESTS`（见「登录保护」）。

### POST /api/auth/verify-email

无需鉴权，验证链接落地页使用。

```json
{ "token": "…" }
```

成功 `200`：`{ "user": { … "emailVerified": true } }`。Token 单次使用、24 小时有效；无效或过期返回 404。

### POST /api/auth/verification/resend

鉴权：需要。为当前未验证账号重新签发验证邮件，返回 `202 { ok, email }`。已验证账号返回 409 `ALREADY_VERIFIED`。

### POST /api/auth/logout

鉴权：需要。吊销当前 Token，返回 `204`。

### GET /api/auth/me

鉴权：需要。

```json
{
  "user": {
    "id": "…",
    "email": "user@example.com",
    "role": "user",
    "displayName": "",
    "disabled": false,
    "createdAt": 1765756800000
  }
}
```

### POST /api/auth/password

修改自己的密码。成功后保留当前会话、吊销其他所有会话。

```json
{ "currentPassword": "password123", "newPassword": "newpassword123" }
```

成功 `200`：`{ "revokedSessions": 2 }`。

错误：400 `INVALID_PASSWORD` / `WEAK_PASSWORD` / `PASSWORD_TOO_LONG`。

### POST /api/auth/forgot

提交密码重置申请。为避免邮箱枚举，无论邮箱是否存在都返回 `202`：

```json
{ "ok": true }
```

申请会出现在管理后台「重置申请」中，由管理员设置临时密码。系统不发送邮件。

---

## 7. 会话

### GET /api/sessions

鉴权：需要。返回当前账号所有未过期会话，`id` 为 Token 的 SHA-256（不是 Token 本身）。

```json
{
  "sessions": [
    {
      "id": "…",
      "createdAt": 1765756800000,
      "lastSeenAt": 1765756900000,
      "expiresAt": 1768352400000,
      "userAgent": "Mozilla/5.0 …",
      "ip": "127.0.0.1",
      "current": true
    }
  ],
  "total": 1
}
```

### DELETE /api/sessions/{id}

吊销自己的某个会话，返回 `204`。不存在返回 404。

### DELETE /api/sessions

吊销除当前会话外的全部会话：

```json
{ "revoked": 2 }
```

---

## 8. 同步

### POST /api/sync

鉴权：需要。

```json
{
  "cursor": 12,
  "batchId": "3f2c1d9e-8a4b-4f6e-9c1d-2b7a5e0f8c11",
  "changes": { "lists": [], "tasks": [], "tombstones": [] }
}
```

响应：

```json
{ "cursor": 13, "lists": [], "tasks": [], "tombstones": [] }
```

字段、LWW 判定与墓碑规则见 [clients/README.md](../clients/README.md)。

---

## 9. 管理后台接口

以下接口全部需要 `admin` 角色，否则 403 `FORBIDDEN`。

### GET /api/admin/users

参数：`limit`、`offset`、`query`（按邮箱或显示名模糊搜索）。

```json
{
  "users": [
    { "id": "…", "email": "user@example.com", "role": "user", "displayName": "", "disabled": false, "createdAt": 1765756800000 }
  ],
  "total": 1,
  "limit": 20,
  "offset": 0
}
```

### PATCH /api/admin/users/{id}

```json
{ "disabled": true }
{ "role": "admin" }
{ "displayName": "张三" }
```

成功 `200`：`{ "user": { … } }`。

- 停用会立即吊销该用户全部会话。
- 不能停用、降级或删除自己（409 `CANNOT_MODIFY_SELF`）。
- 不能移除最后一个管理员（409 `LAST_ADMIN`）。

### DELETE /api/admin/users/{id}

删除账号并级联清理其清单、任务、墓碑、同步批次、会话与重置申请，返回 `204`。

### POST /api/admin/users/{id}/password

管理员直接设置密码（会吊销该用户所有会话）：

```json
{ "password": "temppassword123" }
```

### GET /api/admin/settings

```json
{
  "settings": {
    "siteName": "团队待办",
    "allowRegistration": true,
    "sessionDays": 30,
    "requireEmailVerification": false,
    "maxLoginAttempts": 5,
    "lockoutMinutes": 15
  }
}
```

### PUT /api/admin/settings

请求体为完整设置对象：

| 字段 | 范围 |
| --- | --- |
| `siteName` | 1–80 字符 |
| `sessionDays` | 1–365 |
| `maxLoginAttempts` | 1–20 |
| `lockoutMinutes` | 1–1440 |

`requireEmailVerification` 为 true 时，未验证账号调用 `/api/sync` 返回 403 `EMAIL_NOT_VERIFIED`；登录与会话接口不受影响，便于重发验证邮件。

### GET /api/admin/audit

参数：`limit`、`offset`、`action`（精确匹配，例如 `auth.login`）。

```json
{
  "entries": [
    {
      "id": 12,
      "actorId": "…",
      "actorEmail": "admin@example.com",
      "action": "auth.login",
      "targetId": "…",
      "targetEmail": "admin@example.com",
      "detail": "",
      "ip": "127.0.0.1",
      "createdAt": 1765756800000
    }
  ],
  "total": 1,
  "limit": 20,
  "offset": 0
}
```

记录的动作包括：`setup.completed`、`setup.bootstrap`、`auth.register`、`auth.login`、`auth.login_failed`、`auth.logout`、`auth.password_changed`、`auth.forgot_requested`、`sessions.revoke`、`sessions.revoke_others`、`admin.user_updated`、`admin.user_deleted`、`admin.password_reset`、`admin.settings_updated`、`admin.reset_resolved`。

### GET /api/admin/reset-requests

参数：`status`（`pending` 默认、`resolved`、`all`）、`limit`、`offset`。

```json
{
  "requests": [
    { "id": "…", "userId": "…", "email": "user@example.com", "status": "pending", "createdAt": 1765756800000, "resolvedAt": 0 }
  ],
  "total": 1,
  "limit": 50,
  "offset": 0
}
```

### POST /api/admin/reset-requests/{id}/resolve

```json
{ "password": "temppassword123" }
```

设置临时密码、吊销该用户会话并关闭申请。重复处理返回 409。

### GET /api/admin/stats

```json
{
  "stats": {
    "users": 3,
    "admins": 1,
    "disabledUsers": 0,
    "activeSessions": 2,
    "lists": 5,
    "tasks": 12,
    "pendingResets": 1
  }
}
```

---

## 10. 健康检查

### GET /api/health

```json
{ "ok": true }
```

可用于容器健康检查与反向代理探活。
