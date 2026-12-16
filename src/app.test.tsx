// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import { createBackup } from './backup';
import { todoStorageKey, type TodoList, type TodoTask, type TodoState } from './store';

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
  localStorage.setItem(
    todoStorageKey(accountEmail),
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
    const url = String(input);
    if (url.includes('/api/auth/login') || url.includes('/api/auth/register')) {
      const body = JSON.parse(String(init?.body ?? '{}')) as { email?: string };
      const email = body.email?.trim().toLowerCase() || 'me@example.com';
      return jsonResponse({ token: `token-${email}`, email });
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

function stored(accountEmail?: string): TodoState {
  return JSON.parse(localStorage.getItem(todoStorageKey(accountEmail)) ?? '{}') as TodoState;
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
    seed();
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

  it('创建清单后出现在清单导航中', async () => {
    mockApi();
    seed();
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
    seed();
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

    seed();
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
    expect(Object.keys(stored('me@example.com').pending)).not.toHaveLength(0);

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
      expect(Object.keys(stored('me@example.com').pending)).toHaveLength(0);
    });
  });

  it('登录新账号不继承游客清单，退出后恢复游客空间', async () => {
    mockApi();
    seed();
    render(<App />);
    const user = userEvent.setup();

    expect(screen.getByText('写周报')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'me@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), '12345678');
    await user.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(screen.queryByText('写周报')).not.toBeInTheDocument();
    });
    expect(stored().tasks.some((item) => item.id === 'task_a')).toBe(true);
    await user.click(screen.getByRole('button', { name: '关闭同步与备份' }));
    await user.click(await screen.findByRole('button', { name: '新建清单' }));
    expect(screen.getByRole('textbox', { name: '新清单名称' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.click(screen.getByRole('button', { name: '退出登录' }));
    const listNav = await screen.findByRole('navigation', { name: '清单' });
    await user.click(within(listNav).getByRole('button', { name: '工作' }));
    await waitFor(() => {
      expect(screen.getByText('写周报')).toBeInTheDocument();
    });
  });

  it('A 账号的 pending 不会在退出并登录 B 后上传', async () => {
    const fetchMock = mockApi();
    seed({}, 'a@example.com');
    localStorage.setItem(
      SESSION_KEY,
      JSON.stringify({ token: 'token-a', email: 'a@example.com', cursor: 0, lastSyncAt: null }),
    );
    render(<App />);
    const user = userEvent.setup();

    const listNav = screen.getByRole('navigation', { name: '清单' });
    await user.click(within(listNav).getByRole('button', { name: '工作' }));
    await user.click(screen.getByRole('checkbox', { name: '完成任务：写周报' }));
    await waitFor(() => {
      expect(Object.keys(stored('a@example.com').pending)).toContain('task:task_a');
    });

    await user.click(screen.getByRole('button', { name: '打开同步与备份' }));
    await user.click(screen.getByRole('button', { name: '退出登录' }));
    await user.type(screen.getByPlaceholderText('you@example.com'), 'b@example.com');
    await user.type(screen.getByPlaceholderText('至少 8 位'), '12345678');
    await user.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(
        within(screen.getByRole('dialog')).getByText('b@example.com'),
      ).toBeInTheDocument();
    });
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 1800));
    });

    const syncBodies = fetchMock.mock.calls
      .filter(([input]) => String(input).includes('/api/sync'))
      .map(([, init]) => JSON.parse(String(init?.body)) as {
        changes: { lists: TodoList[]; tasks: TodoTask[] };
      });
    expect(syncBodies.length).toBeGreaterThan(0);
    for (const body of syncBodies) {
      expect(body.changes.tasks.some((task) => task.id === 'task_a')).toBe(false);
      expect(body.changes.lists.some((item) => item.id === 'list_a')).toBe(false);
    }
    expect(stored('b@example.com').tasks).toEqual([]);
  });
});
