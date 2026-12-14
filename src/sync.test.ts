import { describe, expect, it } from 'vitest';
import { collectChanges } from './sync';
import type { TodoList, TodoState, TodoTask } from './store';

const list: TodoList = {
  id: 'l1',
  name: '任务',
  color: '#2564cf',
  createdAt: 1,
  updatedAt: 1,
};

const task: TodoTask = {
  id: 't1',
  listId: 'l1',
  title: '任务一',
  completed: false,
  createdAt: 1,
  updatedAt: 1,
  completedAt: null,
  important: false,
  dueDate: null,
  myDayDate: null,
  reminderAt: null,
  recurrence: null,
};

describe('collectChanges', () => {
  it('collects pending records, tombstones and a revision snapshot', () => {
    const state: TodoState = {
      lists: [list],
      tasks: [task],
      tombstones: [{ entity: 'task', id: 'deleted', deletedAt: 10 }],
      pending: {
        'list:l1': 1,
        'task:deleted': 2,
      },
      changeSeq: 2,
    };
    const { changes, snapshot } = collectChanges(state);
    expect(changes.lists).toHaveLength(1);
    expect(changes.tasks).toHaveLength(0);
    expect(changes.tombstones).toEqual([
      { entity: 'task', id: 'deleted', deletedAt: 10 },
    ]);
    expect(snapshot).toEqual([
      { key: 'list:l1', revision: 1 },
      { key: 'task:deleted', revision: 2 },
    ]);
  });

  it('clears stale pending entries via the snapshot without sending them', () => {
    const state: TodoState = {
      lists: [],
      tasks: [],
      tombstones: [],
      pending: { 'task:missing': 1 },
      changeSeq: 1,
    };
    const { changes, snapshot } = collectChanges(state);
    expect(changes).toEqual({ lists: [], tasks: [], tombstones: [] });
    expect(snapshot).toEqual([{ key: 'task:missing', revision: 1 }]);
  });
});
