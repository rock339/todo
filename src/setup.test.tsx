// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Root } from './Root';

const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function mockFetch(needsSetup: boolean) {
  let initialized = !needsSetup;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    void init;
    const url = String(input);
    if (url.includes('/api/setup/status')) {
      return jsonResponse({ needsSetup: !initialized, siteName: '团队待办', allowRegistration: true });
    }
    if (url.includes('/api/setup/init')) {
      initialized = true;
      return jsonResponse(
        {
          token: 'admin-token',
          email: 'admin@example.com',
          role: 'admin',
          user: {
            id: 'u1',
            email: 'admin@example.com',
            role: 'admin',
            displayName: '管理员',
            disabled: false,
            createdAt: 1,
          },
        },
        201,
      );
    }
    if (url.includes('/api/sync')) {
      return jsonResponse({ cursor: 0, lists: [], tasks: [], tombstones: [] });
    }
    if (url.includes('/api/sessions')) {
      return jsonResponse({ sessions: [], total: 0 });
    }
    throw new Error(`unexpected fetch: ${url}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('首次启动初始化', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('空库时展示初始化向导，提交后创建管理员并进入应用', async () => {
    const fetchMock = mockFetch(true);
    render(<Root />);

    expect(await screen.findByRole('heading', { name: '初始化管理员' })).toBeInTheDocument();

    const user = userEvent.setup();
    await user.clear(screen.getByLabelText('站点名称'));
    await user.type(screen.getByLabelText('站点名称'), '团队待办');
    await user.type(screen.getByLabelText('管理员邮箱'), 'admin@example.com');
    await user.type(screen.getByLabelText('密码'), 'password123');
    await user.type(screen.getByLabelText('确认密码'), 'password123');
    await user.click(screen.getByRole('button', { name: '创建管理员并进入' }));

    await waitFor(() => {
      // 新管理员账号的本地空间是空的，侧栏直接进入“输入清单名称”状态。
      expect(screen.getByRole('textbox', { name: '新清单名称' })).toBeInTheDocument();
    });

    const initCall = fetchMock.mock.calls.find(([input]) => String(input).includes('/api/setup/init'));
    expect(initCall).toBeTruthy();
    expect(JSON.parse(String(initCall?.[1]?.body))).toMatchObject({
      email: 'admin@example.com',
      siteName: '团队待办',
    });

    const saved = JSON.parse(localStorage.getItem(SESSION_KEY) ?? 'null') as {
      token: string;
      role: string;
    } | null;
    expect(saved?.token).toBe('admin-token');
    expect(saved?.role).toBe('admin');
  });

  it('密码不一致时不提交并提示', async () => {
    const fetchMock = mockFetch(true);
    render(<Root />);
    await screen.findByRole('heading', { name: '初始化管理员' });

    const user = userEvent.setup();
    await user.type(screen.getByLabelText('管理员邮箱'), 'admin@example.com');
    await user.type(screen.getByLabelText('密码'), 'password123');
    await user.type(screen.getByLabelText('确认密码'), 'password124');
    await user.click(screen.getByRole('button', { name: '创建管理员并进入' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('两次输入的密码不一致');
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/setup/init'))).toBe(false);
  });

  it('已完成初始化时直接进入待办', async () => {
    mockFetch(false);
    render(<Root />);
    expect(await screen.findByRole('button', { name: '新建清单' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '初始化管理员' })).not.toBeInTheDocument();
  });
});
