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

const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';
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
    });
  } catch {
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

  // 先建索引，把每个 pending 键的线性查找从 O(n) 降到 O(1)；
  // 任务量大且待同步项多时，这一段的差距是数量级的。
  const listsById = new Map(state.lists.map((item) => [item.id, item]));
  const tasksById = new Map(state.tasks.map((item) => [item.id, item]));
  const tombstonesByKey = new Map(
    state.tombstones.map((item) => [`${item.entity}:${item.id}`, item]),
  );

  for (const [key, revision] of Object.entries(state.pending)) {
    snapshot.push({ key, revision });
    const separator = key.indexOf(':');
    const entity = key.slice(0, separator);
    const id = key.slice(separator + 1);
    if (entity === 'list') {
      const list = listsById.get(id);
      if (list) {
        lists.set(id, list);
      } else {
        const tombstone = tombstonesByKey.get(key);
        if (tombstone) tombstones.set(key, tombstone);
      }
    } else if (entity === 'task') {
      const task = tasksById.get(id);
      if (task) {
        tasks.set(id, task);
      } else {
        const tombstone = tombstonesByKey.get(key);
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
): Promise<SyncResult> {
  const batchId =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `batch-${Date.now()}-${Math.random().toString(16).slice(2)}`;

  const data = await postJson<Partial<SyncResult>>(
    '/sync',
    { cursor: session.cursor, batchId, changes },
    session.token,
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

export function loadSyncSession(): SyncSession | null {
  try {
    const raw = window.localStorage.getItem(SESSION_KEY);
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
    window.localStorage.setItem(SESSION_KEY, JSON.stringify(session));
  } catch {
    // 会话写入失败不阻塞离线使用
  }
}

export function clearSyncSession(): void {
  try {
    window.localStorage.removeItem(SESSION_KEY);
  } catch {
    // ignore
  }
}
