// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { loadState, type TodoList, type TodoState, type TodoTask } from './store';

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
