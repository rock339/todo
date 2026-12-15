// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { loadState, todoStorageKey, type TodoList, type TodoState, type TodoTask } from './store';

const STORAGE_KEY = 'microsoft-todo-web:v4';
const CORRUPT_PREFIX = `${STORAGE_KEY}:corrupt:`;

const list: TodoList = {
  id: 'l1',
  name: '任务',
  color: '#2564cf',
  createdAt: 1000,
  updatedAt: 1000,
};

function makeState(): TodoState {
  const task: TodoTask = {
    id: 't1',
    listId: 'l1',
    title: '任务一',
    completed: false,
    createdAt: 1000,
    updatedAt: 1000,
    completedAt: null,
    important: false,
    dueDate: null,
    myDayDate: null,
    reminderAt: null,
    recurrence: null,
  };
  return { lists: [list], tasks: [task], tombstones: [], pending: {}, changeSeq: 0 };
}

describe('loadState 对损坏数据的处理', () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  function corruptKeys(): string[] {
    return Object.keys(window.localStorage).filter((key) => key.startsWith(CORRUPT_PREFIX));
  }

  it('原始内容无法解析时先备份再启动，不清空原文', () => {
    window.localStorage.setItem(STORAGE_KEY, '{"lists": [broken');
    const loaded = loadState();
    expect(loaded.recoveredFromCorruption).toBe(true);
    expect(loaded.state.tasks.length).toBeGreaterThan(0); // 初始引导数据
    const keys = corruptKeys();
    expect(keys).toHaveLength(1);
    expect(window.localStorage.getItem(keys[0])).toBe('{"lists": [broken');
    // 兜底：损坏的原文仍留在原键上，直到第一次正常写入覆盖。
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe('{"lists": [broken');
  });

  it('结构不认识（合法 JSON 但字段缺失）同样走备份', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ hello: 'world' }));
    const loaded = loadState();
    expect(loaded.recoveredFromCorruption).toBe(true);
    expect(corruptKeys()).toHaveLength(1);
  });

  it('正常数据不触发备份，也不产生冗余键', () => {
    const state = makeState();
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    const loaded = loadState();
    expect(loaded.recoveredFromCorruption).toBe(false);
    expect(loaded.state.tasks).toHaveLength(1);
    expect(corruptKeys()).toHaveLength(0);
  });
});

describe('账号存档命名空间', () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it('邮箱归一化后生成稳定且互不相同的键', () => {
    expect(todoStorageKey(' Me@Example.COM ')).toBe(todoStorageKey('me@example.com'));
    expect(todoStorageKey('a@example.com')).not.toBe(todoStorageKey('b@example.com'));
    expect(todoStorageKey(null)).toBe(STORAGE_KEY);
    expect(todoStorageKey('  ')).toBe(STORAGE_KEY);
  });

  it('账号没有本地数据时从空状态开始，不继承游客数据', () => {
    const guest = makeState();
    guest.lists[0].name = '游客清单';
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(guest));

    const loaded = loadState('new@example.com');
    expect(loaded.storageKey).toContain('new%40example.com');
    expect(loaded.state.lists).toEqual([]);
    expect(loaded.state.tasks).toEqual([]);
    expect(loaded.state.pending).toEqual({});
  });

  it('启动恢复老会话时可一次性承接旧全局档，普通账号读取不会承接', () => {
    const legacy = makeState();
    legacy.lists = [{ ...legacy.lists[0], name: '老登录用户的清单' }];
    legacy.pending = {};
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(legacy));

    expect(loadState('old@example.com').state.lists).toEqual([]);
    const adopted = loadState('old@example.com', { adoptLegacyGlobal: true });
    expect(adopted.state.lists[0].name).toBe('老登录用户的清单');
    // 旧数据标记为待同步，登录后能上传到账号，不会只留在本地。
    expect(Object.keys(adopted.state.pending)).toContain('list:l1');
    expect(Object.keys(adopted.state.pending)).toContain('task:t1');
  });

  it('不同账号读取各自的数据，旧全局键只迁移给游客', () => {
    const first = makeState();
    first.lists = [{ ...first.lists[0], name: 'A 的清单' }];
    const second = makeState();
    second.lists = [{ ...second.lists[0], name: 'B 的清单' }];
    window.localStorage.setItem(todoStorageKey('a@example.com'), JSON.stringify(first));
    window.localStorage.setItem(todoStorageKey('b@example.com'), JSON.stringify(second));

    expect(loadState('a@example.com').state.lists[0].name).toBe('A 的清单');
    expect(loadState('b@example.com').state.lists[0].name).toBe('B 的清单');
    expect(loadState().state.lists.length).toBeGreaterThan(0); // 无游客存档时是引导数据
  });
});
