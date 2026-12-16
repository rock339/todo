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
  type SyncChanges,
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

export function useSync(state: TodoState, actions: SyncStoreActions) {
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
  const activeSyncsRef = useRef(new Set<number>());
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
    const activeSyncs = activeSyncsRef.current;
    return () => {
      sessionGenerationRef.current += 1;
      authSequenceRef.current += 1;
      activeSyncs.clear();
    };
  }, []);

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

    const generation = sessionGenerationRef.current;
    const isCurrent = () =>
      sessionGenerationRef.current === generation &&
      sessionRef.current?.token === start.token;
    if (activeSyncsRef.current.has(generation)) {
      // 同一会话的重复触发合并为结束后的一次补跑。
      rerunSyncRef.current = generation;
      return;
    }

    activeSyncsRef.current.add(generation);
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
        const result = await requestSync(
          { ...start, cursor },
          isFirstPage ? firstPage.changes : EMPTY_CHANGES,
        );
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
        saveSyncSession(next);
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

        const next: SyncSession = {
          token: auth.token,
          email: auth.email,
          role: auth.role,
          emailVerified: auth.emailVerified,
          cursor: 0,
          lastSyncAt: null,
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
    if (!session?.token || !online) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 400);
    return () => window.clearTimeout(timer);
  }, [session?.token, sessionVersion, online, syncNow]);

  const pendingCount = Object.keys(state.pending).length;
  const changeSeq = state.changeSeq;

  useEffect(() => {
    if (!session?.token || !online || pendingCount === 0) return;
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 1200);
    return () => window.clearTimeout(timer);
  }, [session?.token, sessionVersion, online, pendingCount, changeSeq, syncNow]);

  useEffect(() => {
    if (
      !continuation ||
      continuation.generation !== sessionGenerationRef.current ||
      !session?.token ||
      !online
    ) {
      return;
    }
    const timer = window.setTimeout(() => {
      void syncNow();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [continuation, session?.token, online, syncNow]);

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
