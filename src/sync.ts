import type {
  PendingSnapshot,
  TodoList,
  TodoState,
  TodoTask,
  Tombstone,
} from './store';

export type SyncChanges = {
  lists: TodoList[];
  tasks: TodoTask[];
  tombstones: Tombstone[];
};

export type SyncResult = {
  cursor: number;
  hasMore: boolean;
  lists: TodoList[];
  tasks: TodoTask[];
  tombstones: Tombstone[];
};

export type SyncSession = {
  token: string;
  email: string;
  role?: 'admin' | 'user';
  emailVerified?: boolean;
  cursor: number;
  lastSyncAt: number | null;
};

export const SYNC_SESSION_KEY = 'microsoft-todo-web:sync-session:v1';
const PROGRESS_KEY_PREFIX = 'microsoft-todo-web:sync-progress:v1:';
const API_BASE = '/api';

export class SyncError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'SyncError';
    this.status = status;
  }
}

async function postJson<T>(
  path: string,
  body: unknown,
  token?: string,
  signal?: AbortSignal,
): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify(body),
      signal,
    });
  } catch {
    if (signal?.aborted) throw new SyncError(0, '同步请求已取消');
    throw new SyncError(0, '网络不可用，稍后会自动重试');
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
    const message =
      data && typeof data === 'object' && typeof (data as { error?: unknown }).error === 'string'
        ? (data as { error: string }).error
        : `请求失败（${response.status}）`;
    throw new SyncError(response.status, message);
  }

  return data as T;
}

export async function loginApi(
  email: string,
  password: string,
): Promise<{ token: string; email: string; role?: 'admin' | 'user'; emailVerified?: boolean }> {
  const data = await postJson<{ token?: unknown; email?: unknown; role?: unknown; user?: { emailVerified?: unknown } }>('/auth/login', {
    email,
    password,
  });
  if (typeof data?.token !== 'string' || typeof data?.email !== 'string') {
    throw new SyncError(0, '登录响应格式不正确');
  }
  const role = data.role === 'admin' || data.role === 'user' ? data.role : undefined;
  const emailVerified = typeof data.user?.emailVerified === 'boolean' ? data.user.emailVerified : undefined;
  return { token: data.token, email: data.email, role, emailVerified };
}

export async function registerApi(
  email: string,
  password: string,
): Promise<{ token: string; email: string; role?: 'admin' | 'user'; emailVerified?: boolean }> {
  const data = await postJson<{ token?: unknown; email?: unknown; role?: unknown; user?: { emailVerified?: unknown } }>(
    '/auth/register',
    { email, password },
  );
  if (typeof data?.token !== 'string' || typeof data?.email !== 'string') {
    throw new SyncError(0, '注册响应格式不正确');
  }
  const role = data.role === 'admin' || data.role === 'user' ? data.role : undefined;
  const emailVerified = typeof data.user?.emailVerified === 'boolean' ? data.user.emailVerified : undefined;
  return { token: data.token, email: data.email, role, emailVerified };
}

export function collectChanges(state: TodoState): {
  changes: SyncChanges;
  snapshot: PendingSnapshot[];
} {
  const lists = new Map<string, TodoList>();
  const tasks = new Map<string, TodoTask>();
  const tombstones = new Map<string, Tombstone>();
  const snapshot: PendingSnapshot[] = [];

  for (const [key, revision] of Object.entries(state.pending)) {
    snapshot.push({ key, revision });
    const separator = key.indexOf(':');
    const entity = key.slice(0, separator);
    const id = key.slice(separator + 1);
    if (entity === 'list') {
      const list = state.lists.find((item) => item.id === id);
      if (list) {
        lists.set(id, list);
      } else {
        const tombstone = state.tombstones.find(
          (item) => item.entity === 'list' && item.id === id,
        );
        if (tombstone) tombstones.set(key, tombstone);
      }
    } else if (entity === 'task') {
      const task = state.tasks.find((item) => item.id === id);
      if (task) {
        tasks.set(id, task);
      } else {
        const tombstone = state.tombstones.find(
          (item) => item.entity === 'task' && item.id === id,
        );
        if (tombstone) tombstones.set(key, tombstone);
      }
    }
  }

  return {
    changes: {
      lists: [...lists.values()],
      tasks: [...tasks.values()],
      tombstones: [...tombstones.values()],
    },
    snapshot,
  };
}

export async function requestSync(
  session: SyncSession,
  changes: SyncChanges,
  signal?: AbortSignal,
): Promise<SyncResult> {
  const batchId =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `batch-${Date.now()}-${Math.random().toString(16).slice(2)}`;

  const data = await postJson<Partial<SyncResult>>(
    '/sync',
    { cursor: session.cursor, batchId, changes },
    session.token,
    signal,
  );

  if (
    !data ||
    typeof data.cursor !== 'number' ||
    !Array.isArray(data.lists) ||
    !Array.isArray(data.tasks) ||
    !Array.isArray(data.tombstones)
  ) {
    throw new SyncError(0, '同步响应格式不正确');
  }

  return {
    cursor: data.cursor,
    hasMore: data.hasMore === true,
    lists: data.lists,
    tasks: data.tasks,
    tombstones: data.tombstones,
  };
}

type TabSyncProgress = { cursor: number; lastSyncAt: number | null };

function progressStorageKey(token: string): string {
  return `${PROGRESS_KEY_PREFIX}${encodeURIComponent(token)}`;
}

/** 同步进度只属于当前标签页，不能借用其他标签页可能尚未合并的 cursor。 */
export function loadSyncProgress(token: string): TabSyncProgress {
  const fallback = { cursor: 0, lastSyncAt: null };
  try {
    const raw = window.sessionStorage.getItem(progressStorageKey(token));
    if (!raw) return fallback;
    const parsed = JSON.parse(raw) as Partial<TabSyncProgress> | null;
    const cursor = typeof parsed?.cursor === 'number' && Number.isFinite(parsed.cursor)
      ? Math.max(0, Math.floor(parsed.cursor))
      : 0;
    return {
      cursor,
      lastSyncAt: typeof parsed?.lastSyncAt === 'number' ? parsed.lastSyncAt : null,
    };
  } catch {
    return fallback;
  }
}

export function saveSyncProgress(token: string, progress: TabSyncProgress): void {
  try {
    window.sessionStorage.setItem(progressStorageKey(token), JSON.stringify(progress));
  } catch {
    // 会话存储不可用时退回内存中的进度，不阻塞同步。
  }
}

export function loadSyncSession(): SyncSession | null {
  try {
    const raw = window.localStorage.getItem(SYNC_SESSION_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<SyncSession> | null;
    if (
      !parsed ||
      typeof parsed.token !== 'string' ||
      typeof parsed.email !== 'string' ||
      typeof parsed.cursor !== 'number'
    ) {
      return null;
    }
    return {
      token: parsed.token,
      email: parsed.email,
      role:
        parsed.role === 'admin' || parsed.role === 'user'
          ? parsed.role
          : undefined,
      emailVerified:
        typeof parsed.emailVerified === 'boolean' ? parsed.emailVerified : undefined,
      cursor: Math.max(0, Math.floor(parsed.cursor)),
      lastSyncAt:
        typeof parsed.lastSyncAt === 'number' ? parsed.lastSyncAt : null,
    };
  } catch {
    return null;
  }
}

export function saveSyncSession(session: SyncSession): void {
  try {
    window.localStorage.setItem(SYNC_SESSION_KEY, JSON.stringify(session));
  } catch {
    // 会话写入失败不阻塞离线使用
  }
}

export function clearSyncSession(): void {
  try {
    window.localStorage.removeItem(SYNC_SESSION_KEY);
  } catch {
    // ignore
  }
}
