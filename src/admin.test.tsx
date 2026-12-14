// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AdminApp } from './admin/AdminApp';

const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

const users = [
  {
    id: 'u1',
    email: 'admin@example.com',
    role: 'admin',
    displayName: '管理员',
    disabled: false,
    emailVerified: true,
    createdAt: 1765756800000,
  },
  {
    id: 'u2',
    email: 'user@example.com',
    role: 'user',
    displayName: '',
    disabled: false,
    emailVerified: false,
    createdAt: 1765756801000,
  },
];

const settings = {
  siteName: '团队待办',
  allowRegistration: true,
  sessionDays: 30,
  requireEmailVerification: false,
  maxLoginAttempts: 5,
  lockoutMinutes: 15,
};

function mockAdminApi() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    if (url.includes('/api/admin/stats')) {
      return jsonResponse({
        stats: {
          users: 2,
          admins: 1,
          disabledUsers: 0,
          activeSessions: 1,
          lists: 3,
          tasks: 5,
          pendingResets: 1,
        },
      });
    }
    if (url.includes('/api/admin/users/') && method === 'PATCH') {
      return jsonResponse({ user: { ...users[1], disabled: true } });
    }
    if (url.includes('/api/admin/users/') && method === 'DELETE') {
      return new Response(null, { status: 204 });
    }
    if (url.includes('/api/admin/users/')) {
      return jsonResponse({ ok: true });
    }
    if (url.includes('/api/admin/users')) {
      return jsonResponse({ users, total: users.length, limit: 10, offset: 0 });
    }
    if (url.includes('/api/admin/settings')) {
      if (method === 'PUT') {
        return jsonResponse({ settings: JSON.parse(String(init?.body)) });
      }
      return jsonResponse({ settings });
    }
    if (url.includes('/api/admin/audit')) {
      return jsonResponse({
        entries: [
          {
            id: 1,
            actorId: 'u1',
            actorEmail: 'admin@example.com',
            action: 'auth.login',
            targetId: 'u1',
            targetEmail: 'admin@example.com',
            detail: '',
            ip: '127.0.0.1',
            createdAt: 1765756800000,
          },
        ],
        total: 1,
        limit: 10,
        offset: 0,
      });
    }
    if (url.includes('/api/admin/reset-requests/') && method === 'POST') {
      return jsonResponse({ user: users[1] });
    }
    if (url.includes('/api/admin/reset-requests')) {
      return jsonResponse({
        requests: [
          {
            id: 'r1',
            userId: 'u2',
            email: 'user@example.com',
            status: 'pending',
            createdAt: 1765756800000,
            resolvedAt: 0,
          },
        ],
        total: 1,
        limit: 50,
        offset: 0,
      });
    }
    throw new Error(`unexpected fetch: ${method} ${url}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('管理后台', () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({
        token: 'admin-token',
        email: 'admin@example.com',
        role: 'admin',
        cursor: 0,
        lastSyncAt: null,
      }),
    );
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('展示概览统计并支持停用用户', async () => {
    const fetchMock = mockAdminApi();
    render(<AdminApp />);

    expect(await screen.findByText('用户总数')).toBeInTheDocument();
    expect(await screen.findByText('任务')).toBeInTheDocument();
    expect(screen.getByText('5')).toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(screen.getByRole('tab', { name: '用户' }));
    expect(await screen.findByText('user@example.com')).toBeInTheDocument();

    const rows = screen.getAllByRole('row');
    const targetRow = rows.find((row) => row.textContent?.includes('user@example.com'));
    expect(targetRow).toBeTruthy();
    await user.click(within(targetRow as HTMLElement).getByRole('button', { name: '停用' }));

    await waitFor(() => {
      const patchCall = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input).includes('/api/admin/users/u2') && init?.method === 'PATCH',
      );
      expect(patchCall).toBeTruthy();
      expect(JSON.parse(String(patchCall?.[1]?.body))).toEqual({ disabled: true });
    });
  });

  it('保存系统设置', async () => {
    const fetchMock = mockAdminApi();
    render(<AdminApp />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('tab', { name: '系统设置' }));
    const siteInput = await screen.findByLabelText('站点名称');
    await user.clear(siteInput);
    await user.type(siteInput, '新站点');
    await user.click(screen.getByRole('button', { name: '保存设置' }));

    await waitFor(() => {
      const putCall = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input).includes('/api/admin/settings') && init?.method === 'PUT',
      );
      expect(putCall).toBeTruthy();
      expect(JSON.parse(String(putCall?.[1]?.body))).toMatchObject({ siteName: '新站点' });
    });
    expect(await screen.findByText('设置已保存')).toBeInTheDocument();
  });

  it('展示审计日志', async () => {
    mockAdminApi();
    render(<AdminApp />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('tab', { name: '审计日志' }));
    expect(await screen.findByText('auth.login')).toBeInTheDocument();
    expect(screen.getByText('127.0.0.1')).toBeInTheDocument();
  });

  it('管理员为重置申请发放临时密码', async () => {
    const fetchMock = mockAdminApi();
    render(<AdminApp />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('tab', { name: '重置申请' }));
    expect(await screen.findByText('user@example.com')).toBeInTheDocument();
    await user.type(screen.getByLabelText('为 user@example.com 设置临时密码'), 'temppass123');
    await user.click(screen.getByRole('button', { name: '生成并关闭申请' }));

    await waitFor(() => {
      const resolveCall = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input).includes('/api/admin/reset-requests/r1/resolve') &&
          init?.method === 'POST',
      );
      expect(resolveCall).toBeTruthy();
      expect(JSON.parse(String(resolveCall?.[1]?.body))).toEqual({ password: 'temppass123' });
    });
  });

  it('非管理员会话被拒绝', () => {
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({
        token: 'user-token',
        email: 'user@example.com',
        role: 'user',
        cursor: 0,
        lastSyncAt: null,
      }),
    );
    mockAdminApi();
    render(<AdminApp />);
    expect(screen.getByRole('heading', { name: /没有管理员权限/ })).toBeInTheDocument();
  });

  it('未登录时要求先登录', () => {
    localStorage.clear();
    mockAdminApi();
    render(<AdminApp />);
    expect(screen.getByRole('heading', { name: '请先登录管理员账号' })).toBeInTheDocument();
  });
});
