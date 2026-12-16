// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';

const STORAGE_KEY = 'microsoft-todo-web:v4';
const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

const sessions = [
  {
    id: 's-current',
    createdAt: 1765756800000,
    lastSeenAt: 1765756800000,
    expiresAt: 1768352400000,
    userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)',
    ip: '127.0.0.1',
    current: true,
  },
  {
    id: 's-other',
    createdAt: 1765756800000,
    lastSeenAt: 1765756800000,
    expiresAt: 1768352400000,
    userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0)',
    ip: '10.0.0.8',
    current: false,
  },
];

function seed() {
  localStorage.setItem(
    STORAGE_KEY,
    JSON.stringify({
      lists: [
        { id: 'list_a', name: '工作', color: '#2564cf', createdAt: 1, updatedAt: 1 },
      ],
      tasks: [],
      tombstones: [],
      pending: {},
      changeSeq: 0,
    }),
  );
  localStorage.setItem(
    SESSION_KEY,
    JSON.stringify({
      token: 'token-1',
      email: 'me@example.com',
      role: 'user',
      cursor: 0,
      lastSyncAt: null,
    }),
  );
}

function mockApi() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    if (url.includes('/api/sync')) {
      return jsonResponse({ cursor: 0, lists: [], tasks: [], tombstones: [] });
    }
    if (url.includes('/api/sessions/') && method === 'DELETE') {
      return new Response(null, { status: 204 });
    }
    if (url.includes('/api/sessions') && method === 'DELETE') {
      return jsonResponse({ revoked: 1 });
    }
    if (url.includes('/api/sessions')) {
      return jsonResponse({ sessions, total: sessions.length });
    }
    throw new Error(`unexpected fetch: ${method} ${url}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('登录设备管理', () => {
  beforeEach(() => {
    localStorage.clear();
    seed();
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('列出设备并吊销单个会话', async () => {
    const fetchMock = mockApi();
    render(<App />);
    const user = userEvent.setup();

    await waitFor(() => {
      const migrated = JSON.parse(
        localStorage.getItem('microsoft-todo-web:v4:account:me%40example.com') ?? '{}',
      ) as { pending?: Record<string, number> };
      expect(migrated.pending).toMatchObject({ 'list:list_a': 1 });
    });

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    expect(await screen.findByText('iPhone')).toBeInTheDocument();
    expect(screen.getByText('当前设备')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '吊销' }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input).includes('/api/sessions/s-other') && init?.method === 'DELETE',
      );
      expect(call).toBeTruthy();
    });
    expect(await screen.findByText('该设备已退出登录')).toBeInTheDocument();
  });

  it('一键退出其他设备', async () => {
    const fetchMock = mockApi();
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await screen.findByText('iPhone');
    await user.click(screen.getByRole('button', { name: '退出其他设备' }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input).endsWith('/api/sessions') &&
          !String(input).includes('/api/sessions/') &&
          init?.method === 'DELETE',
      );
      expect(call).toBeTruthy();
    });
  });
});
