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
  const inFlight = useRef(false);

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
    const current = sessionRef.current;
    if (!current || typeof navigator === 'undefined' || !navigator.onLine) return;
    if (inFlight.current) return;

    inFlight.current = true;
    setSyncing(true);
    setError(null);

    try {
      const { changes, snapshot } = collectChanges(stateRef.current);
      const result = await requestSync(current, changes);
      if (sessionRef.current?.token !== current.token) return;

      actionsRef.current.applySyncSuccess(
        result.lists,
        result.tasks,
        result.tombstones,
        snapshot,
      );
      const next: SyncSession = {
        ...current,
        cursor: result.cursor,
        lastSyncAt: Date.now(),
      };
      saveSyncSession(next);
      sessionRef.current = next;
      setSession(next);
    } catch (err) {
      if (sessionRef.current?.token !== current.token) return;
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
  }, []);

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
