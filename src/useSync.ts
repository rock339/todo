import { useCallback, useEffect, useRef, useState } from 'react';
import {
  normalizeAccountEmail,
  type PendingSnapshot,
  type TodoList,
  type TodoState,
  type TodoTask,
  type Tombstone,
} from './store';
import {
  clearSyncSession,
  collectChanges,
  loadSyncSession,
  loadSyncProgress,
  loginApi,
  registerApi,
  requestSync,
  saveSyncProgress,
  saveSyncSession,
  SYNC_SESSION_KEY,
  SyncError,
  type SyncChanges,
  type SyncResult,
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
const REQUEST_TIMEOUT_MS = 30_000;
const EMPTY_CHANGES: SyncChanges = { lists: [], tasks: [], tombstones: [] };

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
  const [session, setSession] = useState<SyncSession | null>(() => {
    const stored = loadSyncSession();
    if (!stored) return null;
    const progress = loadSyncProgress(stored.token);
    return { ...stored, ...progress };
  });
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
  const checkStorageAccountRef = useRef(storageAccountEmail !== undefined);
  const storageReadyRef = useRef(storageReady);
  const activeSyncsRef = useRef(new Set<number>());
  const abortControllersRef = useRef(new Map<number, AbortController>());
  const sessionGenerationRef = useRef(0);
  const rerunSyncRef = useRef<number | null>(null);
  const authSequenceRef = useRef(0);
  const continuationSequenceRef = useRef(0);
  const [continuation, setContinuation] = useState<{ id: number; generation: number } | null>(null);
  const [sessionVersion, setSessionVersion] = useState(0);

  useEffect(() => {
    sessionRef.current = session;
  }, [session]);

  useEffect(() => {
    stateRef.current = state;
  }, [state]);

  useEffect(() => {
    actionsRef.current = actions;
  }, [actions]);

  useEffect(() => {
    storageAccountRef.current = storageAccountEmail;
    checkStorageAccountRef.current = storageAccountEmail !== undefined;
    storageReadyRef.current = storageReady;
  }, [storageAccountEmail, storageReady]);

  useEffect(() => {
    const activeSyncs = activeSyncsRef.current;
    const abortControllers = abortControllersRef.current;
    return () => {
      sessionGenerationRef.current += 1;
      authSequenceRef.current += 1;
      for (const controller of abortControllers.values()) controller.abort();
      abortControllers.clear();
      activeSyncs.clear();
    };
  }, []);

  useEffect(() => {
    const onOnline = () => setOnline(true);
    const onOffline = () => setOnline(false);
    const onStorage = (event: StorageEvent) => {
      if (event.key !== SYNC_SESSION_KEY) return;
      const next = loadSyncSession();
      const current = sessionRef.current;
      if (next && current && next.token === current.token) {
        // 验证邮箱等资料更新不应重置本标签页的同步进度。
        const merged = {
          ...current,
          role: next.role ?? current.role,
          emailVerified: next.emailVerified ?? current.emailVerified,
        };
        sessionRef.current = merged;
        setSession(merged);
        return;
      }

      sessionGenerationRef.current += 1;
      authSequenceRef.current += 1;
      rerunSyncRef.current = null;
      for (const controller of abortControllersRef.current.values()) controller.abort();
      abortControllersRef.current.clear();
      if (!next) clearSyncSession();
      sessionRef.current = null;
      setSession(null);
      setSessionVersion((value) => value + 1);
      setSyncing(false);
      setAuthBusy(false);
      setError(
        next
          ? '登录账号已在其他标签页切换，请重新登录或刷新页面'
          : '登录状态已在其他标签页退出',
      );
    };
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener('online', onOnline);
      window.removeEventListener('offline', onOffline);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  const syncNow = useCallback(async () => {
    const start = sessionRef.current;
    if (!start || typeof navigator === 'undefined' || !navigator.onLine) return;

    const generation = sessionGenerationRef.current;
    const isCurrent = () =>
      storageReadyRef.current &&
      (!checkStorageAccountRef.current ||
        normalizeAccountEmail(storageAccountRef.current) ===
          normalizeAccountEmail(start.email)) &&
      sessionGenerationRef.current === generation &&
      sessionRef.current?.token === start.token;
    if (!isCurrent()) return;
    if (activeSyncsRef.current.has(generation)) {
      // 同一会话的重复触发合并为结束后的一次补跑。
      rerunSyncRef.current = generation;
      return;
    }

    activeSyncsRef.current.add(generation);
    const abortController = new AbortController();
    abortControllersRef.current.set(generation, abortController);
    setSyncing(true);
    setError(null);
    let needsContinuation = false;
    let progressed = false;

    try {
      // 同一轮只收集一次本地变更；后续页仅拉取增量，避免重复提交和旧快照。
      const firstPage = collectChanges(stateRef.current);
      let cursor = start.cursor;
      for (let page = 0; page < MAX_SYNC_PAGES; page += 1) {
        const isFirstPage = page === 0;
        let timeoutID = 0;
        const timeout = new Promise<never>((_, reject) => {
          timeoutID = window.setTimeout(() => {
            abortController.abort();
            reject(new SyncError(0, '同步请求超时，请稍后重试'));
          }, REQUEST_TIMEOUT_MS);
        });
        let result: SyncResult;
        try {
          result = await Promise.race([
            requestSync(
              { ...start, cursor },
              isFirstPage ? firstPage.changes : EMPTY_CHANGES,
              abortController.signal,
            ),
            timeout,
          ]);
        } finally {
          window.clearTimeout(timeoutID);
        }
        if (!isCurrent()) return;

        const previousCursor = cursor;
        actionsRef.current.applySyncSuccess(
          result.lists,
          result.tasks,
          result.tombstones,
          isFirstPage ? firstPage.snapshot : [],
        );
        cursor = result.cursor;
        const next: SyncSession = {
          ...start,
          cursor,
          lastSyncAt: Date.now(),
        };
        saveSyncProgress(start.token, { cursor, lastSyncAt: next.lastSyncAt });
        sessionRef.current = next;
        setSession(next);
        progressed = true;

        if (!result.hasMore) break;
        if (cursor === previousCursor) {
          setError('同步分页游标未推进，请稍后重试');
          break;
        }
        if (page === MAX_SYNC_PAGES - 1) needsContinuation = true;
      }
    } catch (err) {
      if (!isCurrent()) return;
      if (err instanceof SyncError && err.status === 401) {
        sessionGenerationRef.current += 1;
        abortController.abort();
        clearSyncSession();
        sessionRef.current = null;
        setSession(null);
        setSessionVersion((value) => value + 1);
        setSyncing(false);
        setError('登录已过期，请重新登录');
      } else {
        setError(err instanceof Error ? err.message : '同步失败');
      }
    } finally {
      activeSyncsRef.current.delete(generation);
      if (abortControllersRef.current.get(generation) === abortController) {
        abortControllersRef.current.delete(generation);
      }
      if (isCurrent()) {
        setSyncing(false);
        const requestedRerun = rerunSyncRef.current === generation;
        rerunSyncRef.current = null;
        if (needsContinuation || (requestedRerun && progressed)) {
          continuationSequenceRef.current += 1;
          setContinuation({ id: continuationSequenceRef.current, generation });
        }
      }
    }
  }, []);

  const authenticate = useCallback(
    async (mode: 'login' | 'register', email: string, password: string) => {
      const requestID = ++authSequenceRef.current;
      setAuthBusy(true);
      setError(null);
      try {
        const auth =
          mode === 'login'
            ? await loginApi(email.trim(), password)
            : await registerApi(email.trim(), password);
        if (requestID !== authSequenceRef.current) return false;

        const progress = loadSyncProgress(auth.token);
        const next: SyncSession = {
          token: auth.token,
          email: auth.email,
          role: auth.role,
          emailVerified: auth.emailVerified,
          ...progress,
        };
        sessionGenerationRef.current += 1;
        rerunSyncRef.current = null;
        saveSyncSession(next);
        sessionRef.current = next;
        setSession(next);
        setSessionVersion((value) => value + 1);
        return true;
      } catch (err) {
        if (requestID !== authSequenceRef.current) return false;
        setError(authErrorMessage(err, mode));
        return false;
      } finally {
        if (requestID === authSequenceRef.current) setAuthBusy(false);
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
    authSequenceRef.current += 1;
    sessionGenerationRef.current += 1;
    rerunSyncRef.current = null;
    if (current?.token) {
      void logoutRequest(current.token).catch(() => {
        // 服务端不可达时仍然清理本地会话，避免残留登录态
      });
    }
    clearSyncSession();
    sessionRef.current = null;
    setSession(null);
    setSessionVersion((value) => value + 1);
    setError(null);
    setSyncing(false);
    setAuthBusy(false);
  }, []);

  useEffect(() => {
    if (!session?.token || !online || !storageReady) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 400);
    return () => window.clearTimeout(timer);
  }, [session?.token, sessionVersion, online, storageReady, syncNow]);

  const pendingCount = Object.keys(state.pending).length;
  const changeSeq = state.changeSeq;

  useEffect(() => {
    if (!session?.token || !online || !storageReady || pendingCount === 0) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 1200);
    return () => window.clearTimeout(timer);
  }, [session?.token, sessionVersion, online, storageReady, pendingCount, changeSeq, syncNow]);

  useEffect(() => {
    if (
      !continuation ||
      continuation.generation !== sessionGenerationRef.current ||
      !session?.token ||
      !online ||
      !storageReady
    ) {
      return;
    }
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [continuation, session?.token, online, storageReady, syncNow]);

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
