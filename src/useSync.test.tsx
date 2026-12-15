// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useSync } from './useSync';
import type { TodoState } from './store';

const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';

const emptyState: TodoState = {
  lists: [],
  tasks: [],
  tombstones: [],
  pending: {},
  changeSeq: 0,
};

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function syncBody(init: RequestInit | undefined) {
  return JSON.parse(String(init?.body ?? '{}')) as {
    cursor: number;
    changes: { lists: unknown[]; tasks: unknown[]; tombstones: unknown[] };
  };
}

describe('同步分页', () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 't1', email: 'me@example.com', cursor: 0, lastSyncAt: null }),
    );
    Object.defineProperty(window.navigator, 'onLine', { configurable: true, value: true });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('只有第一页携带本地变更，后续页只拉增量', async () => {
    let call = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      void input;
      void init;
      call += 1;
      if (call === 1) {
        return jsonResponse({
          cursor: 500,
          hasMore: true,
          lists: [],
          tasks: [],
          tombstones: [],
        });
      }
      return jsonResponse({ cursor: 501, lists: [], tasks: [], tombstones: [] });
    });
    vi.stubGlobal('fetch', fetchMock);

    const applySyncSuccess = vi.fn();
    const { unmount } = renderHook(() =>
      useSync(emptyState, { applySyncSuccess }, true, 'me@example.com'),
    );

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2), { timeout: 5000 });

    const first = syncBody(fetchMock.mock.calls[0][1]);
    const second = syncBody(fetchMock.mock.calls[1][1]);
    expect(first.cursor).toBe(0);
    expect(second.cursor).toBe(500);
    expect(second.changes.lists).toHaveLength(0);
    expect(second.changes.tasks).toHaveLength(0);
    expect(second.changes.tombstones).toHaveLength(0);

    const saved = JSON.parse(localStorage.getItem(SESSION_KEY) ?? '{}') as { cursor: number };
    expect(saved.cursor).toBe(501);
    unmount();
  });

  it('达到单次页预算但仍有增量时会自动继续，不会停在已同步', async () => {
    let call = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      void input;
      void init;
      call += 1;
      return jsonResponse({
        cursor: call,
        // 前 20 页都还有增量，第 21 页结束；用于验证不会停在第 20 页。
        hasMore: call <= 20,
        lists: [],
        tasks: [],
        tombstones: [],
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { unmount } = renderHook(() =>
      useSync(emptyState, { applySyncSuccess: vi.fn() }, true, 'me@example.com'),
    );

    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThanOrEqual(21), {
      timeout: 8000,
    });
    const saved = JSON.parse(localStorage.getItem(SESSION_KEY) ?? '{}') as { cursor: number };
    expect(saved.cursor).toBe(21);
    unmount();
  });
});
