// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import {
  loadState,
  todoStorageKey,
  type TodoList,
  type TodoState,
  type TodoTask,
} from './store';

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
    expect(loaded.storageKey).toBe(STORAGE_KEY);
    expect(corruptKeys()).toHaveLength(0);
  });
});

describe('loadState 账号空间隔离', () => {
  beforeEach(() => window.localStorage.clear());

  it('账号没有存档时从空白开始，不读取游客或其他账号数据', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(makeState()));
    const otherKey = todoStorageKey('other@example.com');
    window.localStorage.setItem(otherKey, JSON.stringify(makeState()));

    const loaded = loadState('me@example.com');
    expect(loaded.storageKey).toBe(todoStorageKey('me@example.com'));
    expect(loaded.state.lists).toEqual([]);
    expect(loaded.state.tasks).toEqual([]);
  });

  it('邮箱归一化后使用同一账号键', () => {
    expect(todoStorageKey(' ME@Example.COM ')).toBe(todoStorageKey('me@example.com'));
    expect(todoStorageKey(null)).toBe(STORAGE_KEY);
  });

  it('仅启动恢复会话可承接旧全局档，并把全部实体标记为待同步', () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ ...makeState(), changeSeq: 4 }),
    );

    const activeLogin = loadState('me@example.com');
    expect(activeLogin.state.tasks).toEqual([]);

    const restored = loadState('me@example.com', { adoptLegacyGlobal: true });
    expect(restored.state.tasks).toHaveLength(1);
    expect(restored.state.pending).toMatchObject({
      'list:l1': 4,
      'task:t1': 4,
    });
    expect(restored.state.changeSeq).toBe(4);
  });

  it('账号损坏存档只备份到该账号的存储命名空间', () => {
    const accountKey = todoStorageKey('me@example.com');
    window.localStorage.setItem(accountKey, '{broken');
    const loaded = loadState('me@example.com');

    expect(loaded.state.tasks).toEqual([]);
    expect(loaded.recoveredFromCorruption).toBe(true);
    const backups = Object.keys(window.localStorage).filter((key) =>
      key.startsWith(`${accountKey}:corrupt:`),
    );
    expect(backups).toHaveLength(1);
  });
});
