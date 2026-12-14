import { describe, expect, it } from 'vitest';
import {
  pendingKey,
  todoReducer,
  type TodoList,
  type TodoState,
  type TodoTask,
} from './store';

const list: TodoList = {
  id: 'l1',
  name: '任务',
  color: '#2564cf',
  createdAt: 1000,
  updatedAt: 1000,
};

function makeTask(overrides: Partial<TodoTask> = {}): TodoTask {
  return {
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
    ...overrides,
  };
}

function makeState(tasks: TodoTask[], overrides: Partial<TodoState> = {}): TodoState {
  return {
    lists: [list],
    tasks,
    tombstones: [],
    pending: {},
    changeSeq: 0,
    ...overrides,
  };
}

describe('todoReducer v4 sync metadata', () => {
  it('marks renamed lists as pending', () => {
    const state = makeState([makeTask()]);
    const next = todoReducer(state, {
      type: 'list/rename',
      id: 'l1',
      name: '工作',
      at: 2000,
    });
    expect(next.lists[0]).toMatchObject({ name: '工作', updatedAt: 2000 });
    expect(next.pending[pendingKey('list', 'l1')]).toBe(1);
    expect(next.changeSeq).toBe(1);
  });

  it('creates a tombstone on delete and removes it on restore', () => {
    const task = makeTask();
    const deleted = todoReducer(makeState([task]), {
      type: 'task/delete',
      id: 't1',
      at: 2000,
    });
    expect(deleted.tasks).toHaveLength(0);
    expect(deleted.tombstones).toEqual([
      { entity: 'task', id: 't1', deletedAt: 2000 },
    ]);
    expect(deleted.pending[pendingKey('task', 't1')]).toBe(1);

    const restored = todoReducer(deleted, {
      type: 'task/restore',
      task,
      at: 3000,
    });
    expect(restored.tombstones).toHaveLength(0);
    expect(restored.tasks[0].updatedAt).toBe(3000);
    expect(restored.pending[pendingKey('task', 't1')]).toBe(2);
  });

  it('cascades list deletion into list and task tombstones', () => {
    const task = makeTask();
    const next = todoReducer(makeState([task]), {
      type: 'list/delete',
      id: 'l1',
      at: 2000,
    });
    expect(next.lists).toHaveLength(0);
    expect(next.tasks).toHaveLength(0);
    expect(next.tombstones).toEqual(
      expect.arrayContaining([
        { entity: 'list', id: 'l1', deletedAt: 2000 },
        { entity: 'task', id: 't1', deletedAt: 2000 },
      ]),
    );
    expect(Object.keys(next.pending)).toHaveLength(2);
  });

  it('advances a recurring task and keeps a completed instance', () => {
    const task = makeTask({
      dueDate: '2026-01-31',
      recurrence: { kind: 'monthly' },
    });
    const next = todoReducer(makeState([task]), {
      type: 'task/toggle',
      id: 't1',
      completedAt: 2000,
      instanceId: 't2',
    });
    const active = next.tasks.find((item) => item.id === 't1');
    const completed = next.tasks.find((item) => item.id === 't2');
    expect(active).toMatchObject({
      completed: false,
      dueDate: '2026-02-28',
      // 锚点日被固化下来，下一次按 31 号推进而不是从 28 号开始漂移。
      recurrence: { kind: 'monthly', anchorDay: 31 },
      updatedAt: 2000,
    });
    expect(completed).toMatchObject({
      completed: true,
      dueDate: '2026-01-31',
      recurrence: null,
      completedAt: 2000,
    });
    expect(Object.keys(next.pending)).toHaveLength(2);
    expect(next.changeSeq).toBe(1);

    // 第二次完成：2/28 -> 3/31，不再退化成 3/28。
    const second = todoReducer(next, {
      type: 'task/toggle',
      id: 't1',
      completedAt: 3000,
      instanceId: 't3',
    });
    expect(second.tasks.find((item) => item.id === 't1')).toMatchObject({
      dueDate: '2026-03-31',
      recurrence: { kind: 'monthly', anchorDay: 31 },
    });
  });

  it('applies remote changes and protects pending local edits', () => {
    const t1 = makeTask({ id: 't1', title: '本地一' });
    const t2 = makeTask({ id: 't2', title: '本地二' });
    const state = makeState([t1, t2], {
      pending: {
        [pendingKey('task', 't1')]: 1,
        [pendingKey('task', 't2')]: 2,
      },
      changeSeq: 2,
    });
    const next = todoReducer(state, {
      type: 'sync/success',
      lists: [list],
      tasks: [
        { ...makeTask({ id: 't1', title: '远程一' }), updatedAt: 4000 },
        { ...makeTask({ id: 't2', title: '远程二' }), updatedAt: 4000 },
      ],
      tombstones: [],
      snapshot: [{ key: pendingKey('task', 't1'), revision: 1 }],
    });
    expect(next.tasks.find((item) => item.id === 't1')?.title).toBe('远程一');
    expect(next.tasks.find((item) => item.id === 't2')?.title).toBe('本地二');
    expect(next.pending).toEqual({ [pendingKey('task', 't2')]: 2 });
  });

  it('replaces local data for import and queues everything for sync', () => {
    const importedTask = makeTask({ id: 't9', title: '导入任务', updatedAt: 1000 });
    const next = todoReducer(makeState([makeTask()]), {
      type: 'data/replace',
      lists: [list],
      tasks: [importedTask],
      tombstones: [],
      at: 5000,
    });
    expect(next.tasks).toHaveLength(1);
    expect(next.tasks[0]).toMatchObject({ id: 't9', updatedAt: 5000 });
    expect(next.lists[0].updatedAt).toBe(5000);
    expect(next.pending[pendingKey('task', 't9')]).toBe(1);
    expect(next.pending[pendingKey('list', 'l1')]).toBe(1);
  });
});
