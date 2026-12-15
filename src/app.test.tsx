// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import { createBackup } from './backup';
import type { TodoList, TodoTask, TodoState } from './store';

const STORAGE_KEY = 'microsoft-todo-web:v4:account:me%40example.com';
const GUEST_STORAGE_KEY = 'microsoft-todo-web:v4';
const SESSION_KEY = 'microsoft-todo-web:sync-session:v1';

const list: TodoList = {
  id: 'list_a',
  name: '工作',
  color: '#2564cf',
  createdAt: 1,
  updatedAt: 1,
};

const task: TodoTask = {
  id: 'task_a',
  listId: 'list_a',
  title: '写周报',
  completed: false,
  createdAt: 2,
  updatedAt: 2,
  completedAt: null,
  important: false,
  dueDate: null,
  myDayDate: null,
  reminderAt: null,
  recurrence: null,
};

function seed(state: Partial<TodoState> = {}, accountEmail?: string): void {
  const key = accountEmail
    ? `microsoft-todo-web:v4:account:${encodeURIComponent(accountEmail.toLowerCase())}`
    : GUEST_STORAGE_KEY;
  localStorage.setItem(
    key,
    JSON.stringify({
      lists: [list],
      tasks: [task],
      tombstones: [],
      pending: {},
      changeSeq: 0,
      ...state,
    }),
  );
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function mockApi(overrides: { sync?: () => Response } = {}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    void init;
    const url = String(input);
    if (url.includes('/api/auth/login') || url.includes('/api/auth/register')) {
      let email = 'me@example.com';
      try {
        const body = JSON.parse(String(init?.body ?? '{}')) as { email?: string };
        if (body.email) email = body.email.trim().toLowerCase();
      } catch {
        // 使用默认邮箱，由其他用例覆盖非法请求。
      }
      return jsonResponse({ token: `token-${email}`, email, role: 'user' });
    }
    if (url.includes('/api/sync')) {
      return overrides.sync ? overrides.sync() : jsonResponse({ cursor: 0, lists: [], tasks: [], tombstones: [] });
    }
    if (url.includes('/api/sessions')) {
      return jsonResponse({ sessions: [], total: 0 });
    }
    if (url.includes('/api/setup/status')) {
      return jsonResponse({ needsSetup: false, siteName: 'To Do', allowRegistration: true });
    }
    throw new Error(`unexpected fetch: ${url}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function stored(): TodoState {
  return JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as TodoState;
}

describe('Web 主链路', () => {
  beforeEach(() => {
    localStorage.clear();
    if (typeof File.prototype.text !== 'function') {
      Object.defineProperty(File.prototype, 'text', {
        configurable: true,
        value: function readText(this: File) {
          return new Promise<string>((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = () => resolve(String(reader.result ?? ''));
            reader.onerror = () => reject(reader.error);
            reader.readAsText(this);
          });
        },
      });
    }
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('登录成功后展示账号并把会话写入 localStorage', async () => {
    const fetchMock = mockApi();
    seed({}, 'me@example.com');
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'me@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), '12345678');
    await user.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(
        within(screen.getByRole('dialog')).getByText('me@example.com'),
      ).toBeInTheDocument();
    });

    const saved = JSON.parse(localStorage.getItem(SESSION_KEY) ?? 'null') as {
      token: string;
      email: string;
    } | null;
    expect(saved?.token).toBe('token-me@example.com');
    expect(saved?.email).toBe('me@example.com');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/auth/login',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('登录失败时展示错误提示且不写入会话', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ error: 'unauthorized' }, 401)),
    );
    seed();
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'me@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), 'wrong-pass');
    await user.click(screen.getByRole('button', { name: '登录' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('邮箱或密码不正确');
    expect(localStorage.getItem(SESSION_KEY)).toBeNull();
  });

  it('登录新账号时不继承游客清单，退出后游客数据仍独立保留', async () => {
    mockApi();
    seed(); // 游客空间里有「工作 / 写周报」
    render(<App />);
    const user = userEvent.setup();

    expect(screen.getByText('写周报')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'new@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), '12345678');
    await user.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(within(screen.getByRole('dialog')).getByText('new@example.com')).toBeInTheDocument();
    });
    await waitFor(() => {
      expect(screen.queryByText('写周报')).not.toBeInTheDocument();
    });

    const accountKey = 'microsoft-todo-web:v4:account:new%40example.com';
    await waitFor(() => {
      expect(JSON.parse(localStorage.getItem(accountKey) ?? '{}').lists).toEqual([]);
    });
    // 游客原始数据没有被覆盖，也没有被标记为新账号待同步。
    const guest = JSON.parse(localStorage.getItem(GUEST_STORAGE_KEY) ?? '{}') as TodoState;
    expect(guest.tasks.some((item) => item.title === '写周报')).toBe(true);
    expect(Object.keys(guest.pending)).toHaveLength(0);

    await user.click(screen.getByRole('button', { name: '退出登录' }));
    await waitFor(() => expect(localStorage.getItem(SESSION_KEY)).toBeNull());
    const listNav = screen.getByRole('navigation', { name: '清单' });
    await user.click(await within(listNav).findByRole('button', { name: '工作' }));
    expect(await screen.findByText('写周报')).toBeInTheDocument();
  });

  it('从有未同步修改的 A 切换到 B 时，不会把 A 的 pending 带给 B', async () => {
    const fetchMock = mockApi();
    seed(
      {
        pending: { 'task:task_a': 1 },
        changeSeq: 1,
      },
      'a@example.com',
    );
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-a', email: 'a@example.com', cursor: 0, lastSyncAt: null }),
    );
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.click(screen.getByRole('button', { name: '退出登录' }));
    await waitFor(() => expect(localStorage.getItem(SESSION_KEY)).toBeNull());

    // 游客空间为空，避免与账号数据混淆。
    localStorage.setItem(
      GUEST_STORAGE_KEY,
      JSON.stringify({ lists: [], tasks: [], tombstones: [], pending: {}, changeSeq: 0 }),
    );
    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'b@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), '12345678');
    await user.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(within(screen.getByRole('dialog')).getByText('b@example.com')).toBeInTheDocument();
    });
    const syncCalls = fetchMock.mock.calls.filter(([input]) => String(input).includes('/api/sync'));
    for (const [, init] of syncCalls) {
      const body = JSON.parse(String(init?.body)) as {
        changes: { lists: unknown[]; tasks: TodoTask[]; tombstones: unknown[] };
      };
      expect(body.changes.tasks.some((item) => item.id === 'task_a')).toBe(false);
      expect(body.changes.lists).toHaveLength(0);
    }
  });

  it('老登录用户升级后从旧全局档承接一次数据', async () => {
    mockApi();
    seed(); // 旧版本只有全局键
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-old', email: 'old@example.com', cursor: 7, lastSyncAt: null }),
    );
    render(<App />);

    const listNav = await screen.findByRole('navigation', { name: '清单' });
    await userEvent.setup().click(within(listNav).getByRole('button', { name: '工作' }));
    expect(await screen.findByText('写周报')).toBeInTheDocument();

    const accountKey = 'microsoft-todo-web:v4:account:old%40example.com';
    await waitFor(() => {
      const saved = JSON.parse(localStorage.getItem(accountKey) ?? '{}') as TodoState;
      expect(saved.tasks.some((item) => item.id === 'task_a')).toBe(true);
      expect(Object.keys(saved.pending)).toContain('task:task_a');
    });
  });

  it('创建清单后出现在清单导航中', async () => {
    mockApi();
    seed({}, 'me@example.com');
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-1', email: 'me@example.com', cursor: 0, lastSyncAt: null }),
    );
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '新建清单' }));
    await user.type(screen.getByLabelText('新清单名称'), '购物');
    await user.keyboard('{Enter}');

    const nav = screen.getByRole('navigation', { name: '清单' });
    await waitFor(() => {
      expect(within(nav).getByText('购物')).toBeInTheDocument();
    });
    expect(stored().lists.map((item) => item.name)).toContain('购物');
  });

  it('点击任务圆圈完成任务并进入待同步队列', async () => {
    mockApi();
    seed({}, 'me@example.com');
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-1', email: 'me@example.com', cursor: 0, lastSyncAt: null }),
    );
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('checkbox', { name: '完成任务：写周报' }));

    await waitFor(() => {
      expect(screen.getByRole('checkbox', { name: '取消完成：写周报' })).toBeInTheDocument();
    });
    const state = stored();
    expect(state.tasks.find((item) => item.id === 'task_a')?.completed).toBe(true);
    expect(Object.keys(state.pending)).toContain('task:task_a');
  });

  it('导出 JSON 触发下载，导入 JSON 覆盖本地数据', async () => {
    mockApi();
    const createObjectURL = vi.fn(() => 'blob:todo-backup');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { value: createObjectURL, configurable: true });
    Object.defineProperty(URL, 'revokeObjectURL', { value: revokeObjectURL, configurable: true });
    // jsdom 不支持真实下载，阻止 anchor.click 触发导航报错。
    const anchorClick = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {});

    seed({}, 'me@example.com');
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-1', email: 'me@example.com', cursor: 0, lastSyncAt: null }),
    );
    render(<App />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.click(screen.getByRole('button', { name: '导出 JSON' }));
    expect(createObjectURL).toHaveBeenCalledTimes(1);
    expect(anchorClick).toHaveBeenCalledTimes(1);

    const backup = createBackup({
      lists: [{ id: 'list_b', name: '导入清单', color: '#0f7b8a', createdAt: 5, updatedAt: 5 }],
      tasks: [
        {
          id: 'task_b',
          listId: 'list_b',
          title: '导入的任务',
          completed: false,
          createdAt: 6,
          updatedAt: 6,
          completedAt: null,
          important: false,
          dueDate: null,
          myDayDate: null,
          reminderAt: null,
          recurrence: null,
        },
      ],
      tombstones: [],
    });
    const file = new File([backup], 'todo-backup-2026-12-15.json', {
      type: 'application/json',
    });
    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    await user.upload(fileInput, file);

    await screen.findByText(/将导入/);
    await user.click(screen.getByRole('button', { name: '确认覆盖并导入' }));

    expect(
      await screen.findByText('已导入 1 个清单、1 个任务'),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '关闭同步与备份' }));
    await waitFor(() => {
      expect(screen.getByText('导入的任务')).toBeInTheDocument();
    });
    expect(stored().lists[0].name).toBe('导入清单');
  });

  it('离线写入后恢复在线自动补传', async () => {
    const fetchMock = mockApi();
    seed({}, 'me@example.com');
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-1', email: 'me@example.com', cursor: 0, lastSyncAt: null }),
    );
    Object.defineProperty(window.navigator, 'onLine', { configurable: true, value: false });

    render(<App />);
    const user = userEvent.setup();

    await user.type(screen.getByLabelText('任务标题'), '离线任务');
    await user.keyboard('{Enter}');

    expect(fetchMock).not.toHaveBeenCalled();
    expect(Object.keys(stored().pending)).not.toHaveLength(0);

    Object.defineProperty(window.navigator, 'onLine', { configurable: true, value: true });
    act(() => {
      window.dispatchEvent(new Event('online'));
    });

    await waitFor(
      () => {
        expect(fetchMock).toHaveBeenCalled();
      },
      { timeout: 4000 },
    );

    const syncCall = fetchMock.mock.calls.find(([input]) => String(input).includes('/api/sync'));
    expect(syncCall).toBeTruthy();
    const body = JSON.parse(String(syncCall?.[1]?.body)) as {
      cursor: number;
      batchId: string;
      changes: { tasks: TodoTask[] };
    };
    expect(body.cursor).toBe(0);
    expect(body.batchId.length).toBeGreaterThan(0);
    expect(body.changes.tasks.some((item) => item.title === '离线任务')).toBe(true);

    await waitFor(() => {
      expect(Object.keys(stored().pending)).toHaveLength(0);
    });
  });
});
