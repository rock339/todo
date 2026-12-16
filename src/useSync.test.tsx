// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { TodoList, TodoState } from './store';
import {
  loadSyncSession,
  loginApi,
  requestSync,
  saveSyncSession,
  SYNC_SESSION_KEY,
  type SyncResult,
  type SyncSession,
} from './sync';
import { logout as logoutRequest } from './api';
import { useSync } from './useSync';

vi.mock('./api', () => ({
  logout: vi.fn(),
}));

vi.mock('./sync', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./sync')>();
  return {
    ...actual,
    loginApi: vi.fn(),
    requestSync: vi.fn(),
  };
});

const list: TodoList = {
  id: 'list_a',
  name: '工作',
  color: '#2564cf',
  createdAt: 1,
  updatedAt: 1,
};

function emptyState(): TodoState {
  return { lists: [], tasks: [], tombstones: [], pending: {}, changeSeq: 0 };
}

function session(token: string, email = `${token}@example.com`): SyncSession {
  return { token, email, role: 'user', cursor: 0, lastSyncAt: null };
}

function page(cursor: number, hasMore = false): SyncResult {
  return { cursor, hasMore, lists: [], tasks: [], tombstones: [] };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function setup(
  state = emptyState(),
  storageReady = true,
  storageAccountEmail?: string | null,
) {
  const applySyncSuccess = vi.fn();
  const actions = { applySyncSuccess };
  const hook = renderHook(() =>
    useSync(state, actions, storageReady, storageAccountEmail),
  );
  return { ...hook, applySyncSuccess };
}

describe('useSync 并发与分页', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    sessionStorage.clear();
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true);
    vi.mocked(logoutRequest).mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    vi.useRealTimers();
    vi.restoreAllMocks();
    localStorage.clear();
    sessionStorage.clear();
  });

  it('旧账号请求未结束时，退出并登录新账号仍可立即同步，旧响应不会应用', async () => {
    saveSyncSession(session('token-a', 'a@example.com'));
    const oldRequest = deferred<SyncResult>();
    vi.mocked(requestSync).mockImplementation((current) => {
      if (current.token === 'token-a') return oldRequest.promise;
      return Promise.resolve(page(0));
    });
    vi.mocked(loginApi).mockResolvedValue({
      token: 'token-b',
      email: 'b@example.com',
      role: 'user',
    });

    const { result, applySyncSuccess } = setup();
    let syncA: Promise<void> | undefined;
    await act(async () => {
      syncA = result.current.syncNow();
      await Promise.resolve();
    });
    expect(requestSync).toHaveBeenCalledTimes(1);

    await act(async () => {
      result.current.logout();
      expect(await result.current.login('b@example.com', 'password')).toBe(true);
    });
    await act(async () => {
      await result.current.syncNow();
    });

    expect(requestSync).toHaveBeenCalledTimes(2);
    expect(vi.mocked(requestSync).mock.calls[1][0].token).toBe('token-b');
    expect(result.current.session?.email).toBe('b@example.com');

    const staleList = { ...list, id: 'list_from_a' };
    await act(async () => {
      oldRequest.resolve({ ...page(10), lists: [staleList] });
      await syncA;
    });

    expect(applySyncSuccess).toHaveBeenCalledTimes(1);
    expect(applySyncSuccess.mock.calls[0][0]).toEqual([]);
    expect(result.current.session?.token).toBe('token-b');
    expect(result.current.syncing).toBe(false);
  });

  it('一轮分页只在第一页上传 changes 和 snapshot，后续页提交空变更', async () => {
    saveSyncSession(session('token-a'));
    const state: TodoState = {
      ...emptyState(),
      lists: [list],
      pending: { 'list:list_a': 1 },
      changeSeq: 1,
    };
    vi.mocked(requestSync)
      .mockResolvedValueOnce(page(1, true))
      .mockResolvedValueOnce(page(2, false));

    const { result, applySyncSuccess } = setup(state);
    await act(async () => {
      await result.current.syncNow();
    });

    expect(requestSync).toHaveBeenCalledTimes(2);
    const firstChanges = vi.mocked(requestSync).mock.calls[0][1];
    const secondChanges = vi.mocked(requestSync).mock.calls[1][1];
    expect(firstChanges.lists).toEqual([list]);
    expect(secondChanges).toEqual({ lists: [], tasks: [], tombstones: [] });
    expect(applySyncSuccess.mock.calls[0][3]).toEqual([
      { key: 'list:list_a', revision: 1 },
    ]);
    expect(applySyncSuccess.mock.calls[1][3]).toEqual([]);
  });

  it('连续 20 页仍有 hasMore 时自动发起下一轮并拉到结束', async () => {
    saveSyncSession(session('token-a'));
    vi.mocked(requestSync).mockImplementation(async () => {
      const call = vi.mocked(requestSync).mock.calls.length;
      return page(call, call <= 20);
    });

    const { result } = setup();
    await act(async () => {
      await result.current.syncNow();
    });
    expect(requestSync).toHaveBeenCalledTimes(20);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(requestSync).toHaveBeenCalledTimes(21);
    expect(result.current.session?.cursor).toBe(21);
    expect(result.current.syncing).toBe(false);
  });

  it('较慢的旧登录响应不能覆盖后完成的新登录', async () => {
    const first = deferred<Awaited<ReturnType<typeof loginApi>>>();
    const second = deferred<Awaited<ReturnType<typeof loginApi>>>();
    vi.mocked(loginApi)
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);

    const { result } = setup();
    let loginA: Promise<boolean> | undefined;
    let loginB: Promise<boolean> | undefined;
    act(() => {
      loginA = result.current.login('a@example.com', 'password');
      loginB = result.current.login('b@example.com', 'password');
    });

    await act(async () => {
      second.resolve({ token: 'token-b', email: 'b@example.com', role: 'user' });
      expect(await loginB).toBe(true);
    });
    expect(result.current.session?.email).toBe('b@example.com');

    await act(async () => {
      first.resolve({ token: 'token-a', email: 'a@example.com', role: 'user' });
      expect(await loginA).toBe(false);
    });
    expect(result.current.session?.email).toBe('b@example.com');
    expect(result.current.authBusy).toBe(false);
  });

  it('翻页进度只写入当前标签页，不覆盖其他标签页共享的会话游标', async () => {
    saveSyncSession(session('token-a'));
    vi.mocked(requestSync).mockResolvedValue(page(500));

    const first = setup();
    await act(async () => {
      await first.result.current.syncNow();
    });

    expect(loadSyncSession()?.cursor).toBe(0);
    expect(first.result.current.session?.cursor).toBe(500);
    first.unmount();

    const second = setup();
    expect(second.result.current.session?.cursor).toBe(500);
  });

  it('其他标签页退出后中止旧操作，旧响应不会恢复共享会话', async () => {
    saveSyncSession(session('token-a'));
    const oldRequest = deferred<SyncResult>();
    vi.mocked(requestSync).mockReturnValue(oldRequest.promise);
    const { result, applySyncSuccess } = setup();

    let sync: Promise<void> | undefined;
    await act(async () => {
      sync = result.current.syncNow();
      await Promise.resolve();
    });

    act(() => {
      localStorage.removeItem(SYNC_SESSION_KEY);
      window.dispatchEvent(
        new StorageEvent('storage', { key: SYNC_SESSION_KEY, newValue: null }),
      );
    });
    expect(result.current.session).toBeNull();

    await act(async () => {
      oldRequest.resolve(page(10));
      await sync;
    });

    expect(applySyncSuccess).not.toHaveBeenCalled();
    expect(loadSyncSession()).toBeNull();
    expect(result.current.syncing).toBe(false);
  });

  it('存档尚未就绪或账号不匹配时不发送同步请求', async () => {
    saveSyncSession(session('token-a', 'a@example.com'));
    vi.mocked(requestSync).mockResolvedValue(page(0));

    const notReady = setup(emptyState(), false, 'a@example.com');
    await act(async () => {
      await notReady.result.current.syncNow();
    });
    expect(requestSync).not.toHaveBeenCalled();
    notReady.unmount();

    const mismatch = setup(emptyState(), true, 'b@example.com');
    await act(async () => {
      await mismatch.result.current.syncNow();
    });
    expect(requestSync).not.toHaveBeenCalled();
    expect(mismatch.applySyncSuccess).not.toHaveBeenCalled();
  });

  it('请求期间存档账号切换后，旧响应不会应用到新空间', async () => {
    saveSyncSession(session('token-a', 'a@example.com'));
    const oldRequest = deferred<SyncResult>();
    vi.mocked(requestSync).mockReturnValue(oldRequest.promise);
    const applySyncSuccess = vi.fn();
    const { result, rerender } = renderHook(
      ({ ready, email }) =>
        useSync(emptyState(), { applySyncSuccess }, ready, email),
      { initialProps: { ready: true, email: 'a@example.com' } },
    );

    let sync: Promise<void> | undefined;
    await act(async () => {
      sync = result.current.syncNow();
      await Promise.resolve();
    });

    rerender({ ready: true, email: 'b@example.com' });

    await act(async () => {
      oldRequest.resolve(page(10));
      await sync;
    });
    expect(applySyncSuccess).not.toHaveBeenCalled();
  });

  it('请求超过 30 秒后结束本轮并允许重试，不推进游标', async () => {
    saveSyncSession(session('token-a'));
    vi.mocked(requestSync)
      .mockReturnValueOnce(new Promise<SyncResult>(() => {}))
      .mockResolvedValueOnce(page(0));
    const { result } = setup();

    let sync: Promise<void> | undefined;
    await act(async () => {
      sync = result.current.syncNow();
      await Promise.resolve();
    });
    expect(result.current.syncing).toBe(true);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
      await sync;
    });

    expect(result.current.error).toBe('同步请求超时，请稍后重试');
    expect(result.current.session?.cursor).toBe(0);
    expect(result.current.syncing).toBe(false);

    await act(async () => {
      await result.current.syncNow();
    });
    expect(requestSync).toHaveBeenCalledTimes(2);
    expect(result.current.error).toBeNull();
  });
});
