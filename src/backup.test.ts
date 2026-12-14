import { describe, expect, it } from 'vitest';
import { createBackup, parseBackup, type BackupData } from './backup';
import type { TodoList, TodoTask } from './store';

const list: TodoList = {
  id: 'l1',
  name: '工作',
  color: '#2564cf',
  createdAt: 1000,
  updatedAt: 1000,
};

const task: TodoTask = {
  id: 't1',
  listId: 'l1',
  title: '写周报',
  completed: false,
  createdAt: 1000,
  updatedAt: 1000,
  completedAt: null,
  important: true,
  dueDate: '2026-12-15',
  myDayDate: null,
  reminderAt: null,
  recurrence: { kind: 'weekly' },
};

const data: BackupData = {
  lists: [list],
  tasks: [task],
  tombstones: [{ entity: 'task', id: 't-gone', deletedAt: 900 }],
};

describe('backup', () => {
  it('round-trips an exported backup', () => {
    const parsed = parseBackup(createBackup(data));
    expect(parsed.lists).toHaveLength(1);
    expect(parsed.tasks).toHaveLength(1);
    expect(parsed.tasks[0]).toMatchObject({
      title: '写周报',
      important: true,
      recurrence: { kind: 'weekly' },
    });
    expect(parsed.tombstones).toEqual(data.tombstones);
  });

  it('accepts a legacy-shaped object without app or schema fields', () => {
    const parsed = parseBackup(
      JSON.stringify({ lists: [list], tasks: [task] }),
    );
    expect(parsed.lists[0].name).toBe('工作');
    expect(parsed.tasks[0].updatedAt).toBe(1000);
  });

  it('rejects tasks that point to a missing list', () => {
    expect(() =>
      parseBackup(
        JSON.stringify({
          lists: [list],
          tasks: [{ ...task, listId: 'missing' }],
        }),
      ),
    ).toThrow(/不存在的清单/);
  });

  it('rejects duplicate ids and future schema versions', () => {
    expect(() =>
      parseBackup(JSON.stringify({ lists: [list, list], tasks: [] })),
    ).toThrow(/重复/);
    expect(() =>
      parseBackup(
        JSON.stringify({ schemaVersion: 99, lists: [list], tasks: [] }),
      ),
    ).toThrow(/版本高于/);
  });

  it('drops active records that are tombstoned in the same file', () => {
    const parsed = parseBackup(
      JSON.stringify({
        lists: [list],
        tasks: [task],
        tombstones: [{ entity: 'list', id: 'l1', deletedAt: 2000 }],
      }),
    );
    expect(parsed.lists).toHaveLength(0);
    expect(parsed.tasks).toHaveLength(0);
    expect(parsed.tombstones).toHaveLength(1);
  });
});
