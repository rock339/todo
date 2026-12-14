const API_BASE = '/api';

export type Role = 'admin' | 'user';

export type AuthUser = {
  id: string;
  email: string;
  role: Role;
  displayName: string;
  disabled: boolean;
  emailVerified: boolean;
  createdAt: number;
};

export type SetupStatus = {
  needsSetup: boolean;
  siteName: string;
  allowRegistration: boolean;
};

export type SessionInfo = {
  id: string;
  createdAt: number;
  lastSeenAt: number;
  expiresAt: number;
  userAgent: string;
  ip: string;
  current: boolean;
};

export type SystemSettings = {
  siteName: string;
  allowRegistration: boolean;
  sessionDays: number;
  requireEmailVerification: boolean;
  maxLoginAttempts: number;
  lockoutMinutes: number;
};

export type AuditEntry = {
  id: number;
  actorId: string;
  actorEmail: string;
  action: string;
  targetId: string;
  targetEmail: string;
  detail: string;
  ip: string;
  createdAt: number;
};

export type ResetRequest = {
  id: string;
  userId: string;
  email: string;
  status: string;
  createdAt: number;
  resolvedAt: number;
};

export type AdminStats = Record<string, number>;

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, message: string, code = 'ERROR') {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

type RequestOptions = {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  token?: string | null;
};

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, token } = options;
  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      method,
      headers: {
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, '网络不可用，请稍后重试', 'NETWORK');
  }

  const text = await response.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }

  if (!response.ok) {
    const payload = (data ?? {}) as { error?: unknown; code?: unknown };
    const message = typeof payload.error === 'string' && payload.error
      ? payload.error
      : `请求失败（${response.status}）`;
    const code = typeof payload.code === 'string' && payload.code ? payload.code : 'ERROR';
    throw new ApiError(response.status, message, code);
  }

  return data as T;
}

// ---- 初始化 ----

export function getSetupStatus(): Promise<SetupStatus> {
  return request<SetupStatus>('/setup/status');
}

export function initSetup(payload: {
  email: string;
  password: string;
  siteName: string;
}): Promise<{ token: string; email: string; role: Role; user: AuthUser }> {
  return request('/setup/init', { method: 'POST', body: payload });
}

// ---- 账户 ----

export function getMe(token: string): Promise<{ user: AuthUser }> {
  return request('/auth/me', { token });
}

export function logout(token: string): Promise<void> {
  return request<void>('/auth/logout', { method: 'POST', token });
}

export function changePassword(
  token: string,
  currentPassword: string,
  newPassword: string,
): Promise<{ revokedSessions: number }> {
  return request('/auth/password', {
    method: 'POST',
    token,
    body: { currentPassword, newPassword },
  });
}

export function requestPasswordReset(email: string): Promise<{ ok: boolean }> {
  return request('/auth/forgot', { method: 'POST', body: { email } });
}

export function verifyEmail(token: string): Promise<{ user: AuthUser }> {
  return request('/auth/verify-email', { method: 'POST', body: { token } });
}

export function resendVerification(token: string): Promise<{ ok: boolean; email: string }> {
  return request('/auth/verification/resend', { method: 'POST', token });
}

// ---- 会话 ----

export function listSessions(token: string): Promise<{ sessions: SessionInfo[]; total: number }> {
  return request('/sessions', { token });
}

export function revokeSession(token: string, sessionId: string): Promise<void> {
  return request<void>(`/sessions/${encodeURIComponent(sessionId)}`, {
    method: 'DELETE',
    token,
  });
}

export function revokeOtherSessions(token: string): Promise<{ revoked: number }> {
  return request('/sessions', { method: 'DELETE', token });
}

// ---- 管理后台 ----

export function adminListUsers(
  token: string,
  params: { limit?: number; offset?: number; query?: string } = {},
): Promise<{ users: AuthUser[]; total: number; limit: number; offset: number }> {
  const search = new URLSearchParams();
  if (params.limit) search.set('limit', String(params.limit));
  if (params.offset) search.set('offset', String(params.offset));
  if (params.query) search.set('query', params.query);
  const suffix = search.toString() ? `?${search.toString()}` : '';
  return request(`/admin/users${suffix}`, { token });
}

export function adminUpdateUser(
  token: string,
  userId: string,
  patch: { disabled?: boolean; role?: Role; displayName?: string },
): Promise<{ user: AuthUser }> {
  return request(`/admin/users/${encodeURIComponent(userId)}`, {
    method: 'PATCH',
    token,
    body: patch,
  });
}

export function adminDeleteUser(token: string, userId: string): Promise<void> {
  return request<void>(`/admin/users/${encodeURIComponent(userId)}`, {
    method: 'DELETE',
    token,
  });
}

export function adminSetPassword(token: string, userId: string, password: string): Promise<{ ok: boolean }> {
  return request(`/admin/users/${encodeURIComponent(userId)}/password`, {
    method: 'POST',
    token,
    body: { password },
  });
}

export function adminGetSettings(token: string): Promise<{ settings: SystemSettings }> {
  return request('/admin/settings', { token });
}

export function adminUpdateSettings(
  token: string,
  settings: SystemSettings,
): Promise<{ settings: SystemSettings }> {
  return request('/admin/settings', { method: 'PUT', token, body: settings });
}

export function adminListAudit(
  token: string,
  params: { limit?: number; offset?: number; action?: string } = {},
): Promise<{ entries: AuditEntry[]; total: number; limit: number; offset: number }> {
  const search = new URLSearchParams();
  if (params.limit) search.set('limit', String(params.limit));
  if (params.offset) search.set('offset', String(params.offset));
  if (params.action) search.set('action', params.action);
  const suffix = search.toString() ? `?${search.toString()}` : '';
  return request(`/admin/audit${suffix}`, { token });
}

export function adminListResetRequests(
  token: string,
  params: { limit?: number; offset?: number; status?: string } = {},
): Promise<{ requests: ResetRequest[]; total: number; limit: number; offset: number }> {
  const search = new URLSearchParams();
  if (params.limit) search.set('limit', String(params.limit));
  if (params.offset) search.set('offset', String(params.offset));
  if (params.status) search.set('status', params.status);
  const suffix = search.toString() ? `?${search.toString()}` : '';
  return request(`/admin/reset-requests${suffix}`, { token });
}

export function adminResolveResetRequest(
  token: string,
  requestId: string,
  password: string,
): Promise<{ user: AuthUser }> {
  return request(`/admin/reset-requests/${encodeURIComponent(requestId)}/resolve`, {
    method: 'POST',
    token,
    body: { password },
  });
}

export function adminGetStats(token: string): Promise<{ stats: AdminStats }> {
  return request('/admin/stats', { token });
}

export function formatDateTime(timestamp: number): string {
  if (!timestamp) return '—';
  return new Date(timestamp).toLocaleString('zh-CN', { hour12: false });
}
