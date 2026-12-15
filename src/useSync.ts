import { useCallback, useEffect, useRef, useState } from 'react';
import type {
  PendingSnapshot,
  TodoList,
  TodoState,
  TodoTask,
  Tombstone,
} from './store';
import {
  clearSyncSession,
  collectChanges,
  loadSyncSession,
  loginApi,
  registerApi,
  requestSync,
  saveSyncSession,
  SyncError,
  type SyncSession,
} from './sync';
import { logout as logoutRequest } from './api';

export type SyncStatus =
  | 'signed-out'
  | 'offline'
  | 'syncing'
  | 'error'
  | 'pending'
  | 'synced';

/** 单次 syncNow 最多翻多少页增量，防止服务端异常时无限循环。 */
const MAX_SYNC_PAGES = 20;

type SyncStoreActions = {
  applySyncSuccess: (
    lists: TodoList[],
    tasks: TodoTask[],
    tombstones: Tombstone[],
    snapshot: PendingSnapshot[],
  ) => void;
};

function authErrorMessage(error: unknown, mode: 'login' | 'register'): string {
  if (error instanceof SyncError) {
    if (error.status === 401) return '邮箱或密码不正确';
    if (error.status === 409) return '该邮箱已注册，请直接登录';
    if (error.status === 400) return error.message || '请检查邮箱与密码格式';
    if (error.status === 403 || error.status === 429) return error.message;
    if (error.status === 0) return error.message;
  }
  return mode === 'login' ? '登录失败，请稍后重试' : '注册失败，请稍后重试';
}

function normalizeAccountEmail(email?: string | null): string | null {
  const normalized = email?.trim().toLowerCase();
  return normalized || null;
}

export function useSync(
  state: TodoState,
  actions: SyncStoreActions,
  storageReady = true,
  storageAccountEmail?: string | null,
) {
  const [session, setSession] = useState<SyncSession | null>(() => loadSyncSession());
  const [online, setOnline] = useState(() =>
    typeof navigator === 'undefined' ? true : navigator.onLine,
  );
  const [syncing, setSyncing] = useState(false);
  const [authBusy, setAuthBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const sessionRef = useRef(session);
  const stateRef = useRef(state);
  const actionsRef = useRef(actions);
  const storageAccountRef = useRef(storageAccountEmail);
  const inFlight = useRef(false);

  useEffect(() => {
    sessionRef.current = session;
  }, [session]);

  useEffect(() => {
    storageAccountRef.current = storageAccountEmail;
  }, [storageAccountEmail]);

  useEffect(() => {
    stateRef.current = state;
  }, [state]);

  useEffect(() => {
    actionsRef.current = actions;
  }, [actions]);

  useEffect(() => {
    const onOnline = () => setOnline(true);
    const onOffline = () => setOnline(false);
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);
    return () => {
      window.removeEventListener('online', onOnline);
      window.removeEventListener('offline', onOffline);
    };
  }, []);

  const syncNow = useCallback(async () => {
    const start = sessionRef.current;
    if (!start || typeof navigator === 'undefined' || !navigator.onLine) return;
    if (!storageReady || inFlight.current) return;

    const identity = normalizeAccountEmail(start.email);
    const isCurrent = () => {
      const current = sessionRef.current;
      return (
        current?.token === start.token &&
        normalizeAccountEmail(current.email) === identity &&
        normalizeAccountEmail(storageAccountRef.current) === identity
      );
    };
    // 会话已切换但 App 还没完成存档装载时，绝不能拿上一账号的 state 发包。
    if (!isCurrent()) return;

    inFlight.current = true;
    setSyncing(true);
    setError(null);

    try {
      // 服务端对单次增量有上限，hasMore 为真时继续拉下一页，避免只同步了一半。
      let cursor = start.cursor;
      for (let page = 0; page < MAX_SYNC_PAGES; page += 1) {
        if (!isCurrent()) return;
        const { changes, snapshot } = collectChanges(stateRef.current);
        const result = await requestSync({ ...start, cursor }, changes);
        if (!isCurrent()) return;

        actionsRef.current.applySyncSuccess(
          result.lists,
          result.tasks,
          result.tombstones,
          snapshot,
        );
        cursor = result.cursor;
        const next: SyncSession = {
          ...start,
          cursor,
          lastSyncAt: Date.now(),
        };
        saveSyncSession(next);
        sessionRef.current = next;
        setSession(next);
        if (!result.hasMore) break;
      }
    } catch (err) {
      if (!isCurrent()) return;
      if (err instanceof SyncError && err.status === 401) {
        clearSyncSession();
        sessionRef.current = null;
        setSession(null);
        setError('登录已过期，请重新登录');
      } else {
        setError(err instanceof Error ? err.message : '同步失败');
      }
    } finally {
      inFlight.current = false;
      setSyncing(false);
    }
  }, [storageReady]);

  const authenticate = useCallback(
    async (mode: 'login' | 'register', email: string, password: string) => {
      setAuthBusy(true);
      setError(null);
      try {
        const auth =
          mode === 'login'
            ? await loginApi(email.trim(), password)
            : await registerApi(email.trim(), password);
        const next: SyncSession = {
          token: auth.token,
          email: auth.email,
          role: auth.role,
          emailVerified: auth.emailVerified,
          cursor: 0,
          lastSyncAt: null,
        };
        saveSyncSession(next);
        sessionRef.current = next;
        setSession(next);
        return true;
      } catch (err) {
        setError(authErrorMessage(err, mode));
        return false;
      } finally {
        setAuthBusy(false);
      }
    },
    [],
  );

  const login = useCallback(
    (email: string, password: string) => authenticate('login', email, password),
    [authenticate],
  );

  const register = useCallback(
    (email: string, password: string) => authenticate('register', email, password),
    [authenticate],
  );

  const logout = useCallback(() => {
    const current = sessionRef.current;
    if (current?.token) {
      void logoutRequest(current.token).catch(() => {
        // 服务端不可达时仍然清理本地会话，避免残留登录态
      });
    }
    clearSyncSession();
    sessionRef.current = null;
    setSession(null);
    setError(null);
    setSyncing(false);
  }, []);

  useEffect(() => {
    if (!session?.token || !online) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 400);
    return () => window.clearTimeout(timer);
  }, [session?.token, online, syncNow]);

  const pendingCount = Object.keys(state.pending).length;

  useEffect(() => {
    if (!session?.token || !online || pendingCount === 0) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 1200);
    return () => window.clearTimeout(timer);
  }, [session?.token, online, pendingCount, syncNow]);

  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === 'visible' && sessionRef.current) {
        void syncNow();
      }
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  }, [syncNow]);

  const status: SyncStatus = !session
    ? 'signed-out'
    : !online
      ? 'offline'
      : syncing
        ? 'syncing'
        : error
          ? 'error'
          : pendingCount > 0
            ? 'pending'
            : 'synced';

  return {
    session,
    status,
    online,
    pendingCount,
    syncing,
    authBusy,
    error,
    lastSyncAt: session?.lastSyncAt ?? null,
    syncNow,
    login,
    register,
    logout,
    clearError: () => setError(null),
  };
}
