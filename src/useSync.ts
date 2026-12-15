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

/** 单次 syncNow 最多翻多少页增量；超出后自动安排下一次继续拉取。 */
const MAX_SYNC_PAGES = 20;

const EMPTY_CHANGES = { lists: [], tasks: [], tombstones: [] };

function normalizeAccountEmail(email?: string | null): string | null {
  const normalized = email?.trim().toLowerCase();
  return normalized || null;
}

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
  const [continueToken, setContinueToken] = useState(0);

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
    const isCurrent = () =>
      sessionRef.current?.token === start.token &&
      normalizeAccountEmail(sessionRef.current?.email) === identity &&
      normalizeAccountEmail(storageAccountRef.current) === identity;
    // 会话已切换但存档还没装载完成时，绝不能拿上一账号的 state 发包。
    if (!isCurrent()) return;

    inFlight.current = true;
    setSyncing(true);
    setError(null);
    let hasMore = false;

    try {
      // 本地变更只在第一页上传；后续页只拉增量，避免同一批修改被重复提交。
      const { changes, snapshot } = collectChanges(stateRef.current);
      let cursor = start.cursor;
      for (let page = 0; page < MAX_SYNC_PAGES; page += 1) {
        const previousCursor = cursor;
        const result = await requestSync(
          { ...start, cursor },
          page === 0 ? changes : EMPTY_CHANGES,
        );
        if (!isCurrent()) return;

        actionsRef.current.applySyncSuccess(
          result.lists,
          result.tasks,
          result.tombstones,
          page === 0 ? snapshot : [],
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
        hasMore = result.hasMore;
        if (!hasMore) break;
        // 防御：游标没有推进时立即停止，避免服务端异常导致无限翻页。
        if (cursor === previousCursor) {
          hasMore = false;
          break;
        }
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
      // 达到单次页预算但仍有增量时，自动再拉一轮，避免停在“已同步”。
      if (hasMore) setContinueToken((value) => value + 1);
    }
  }, [storageReady]);

  // 页预算用尽后继续拉取；inFlight 保证同一时刻只有一个同步请求。
  useEffect(() => {
    if (continueToken === 0) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [continueToken, syncNow]);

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
