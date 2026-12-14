import { isDateKey } from './date';
import { normalizeRecurrence } from './recurrence';
import type { TodoList, TodoTask, Tombstone } from './store';

export type BackupData = {
  lists: TodoList[];
  tasks: TodoTask[];
  tombstones: Tombstone[];
};

export const BACKUP_APP = 'microsoft-todo-web';
export const BACKUP_SCHEMA_VERSION = 4;
const MAX_BACKUP_BYTES = 10 * 1024 * 1024;

function asTimestamp(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function asNullableTimestamp(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

export function createBackup(data: BackupData): string {
  return JSON.stringify(
    {
      app: BACKUP_APP,
      schemaVersion: BACKUP_SCHEMA_VERSION,
      exportedAt: new Date().toISOString(),
      lists: data.lists,
      tasks: data.tasks,
      tombstones: data.tombstones,
    },
    null,
    2,
  );
}

export function parseBackup(text: string): BackupData {
  if (text.length > MAX_BACKUP_BYTES) {
    throw new Error('备份文件超过 10 MB，无法导入');
  }

  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch {
    throw new Error('文件不是有效的 JSON');
  }

  if (!raw || typeof raw !== 'object') {
    throw new Error('备份内容格式不正确');
  }

  const source = raw as {
    app?: unknown;
    schemaVersion?: unknown;
    lists?: unknown;
    tasks?: unknown;
    tombstones?: unknown;
  };

  if (
    typeof source.schemaVersion === 'number' &&
    source.schemaVersion > BACKUP_SCHEMA_VERSION
  ) {
    throw new Error('备份版本高于当前应用版本，请升级后再导入');
  }
  if (!Array.isArray(source.lists) || !Array.isArray(source.tasks)) {
    throw new Error('备份缺少 lists 或 tasks 数组');
  }

  const seenListIds = new Set<string>();
  const lists: TodoList[] = source.lists.map((item, index) => {
    if (!item || typeof item !== 'object') {
      throw new Error(`第 ${index + 1} 个清单格式不正确`);
    }
    const list = item as Partial<TodoList>;
    if (typeof list.id !== 'string' || !list.id.trim()) {
      throw new Error(`第 ${index + 1} 个清单缺少 id`);
    }
    if (typeof list.name !== 'string' || !list.name.trim()) {
      throw new Error(`第 ${index + 1} 个清单缺少名称`);
    }
    if (seenListIds.has(list.id)) {
      throw new Error(`清单 id 重复：${list.id}`);
    }
    seenListIds.add(list.id);
    const createdAt = asTimestamp(list.createdAt, Date.now());
    return {
      id: list.id,
      name: list.name.trim().slice(0, 40),
      color: typeof list.color === 'string' ? list.color : '#2564cf',
      createdAt,
      updatedAt: asTimestamp(list.updatedAt, createdAt),
    };
  });

  const listIds = new Set(lists.map((list) => list.id));
  const seenTaskIds = new Set<string>();
  const tasks: TodoTask[] = source.tasks.map((item, index) => {
    if (!item || typeof item !== 'object') {
      throw new Error(`第 ${index + 1} 个任务格式不正确`);
    }
    const task = item as Partial<TodoTask>;
    if (typeof task.id !== 'string' || !task.id.trim()) {
      throw new Error(`第 ${index + 1} 个任务缺少 id`);
    }
    if (typeof task.listId !== 'string' || !listIds.has(task.listId)) {
      throw new Error(`任务「${task.title ?? task.id}」引用了不存在的清单`);
    }
    if (typeof task.title !== 'string' || !task.title.trim()) {
      throw new Error(`第 ${index + 1} 个任务缺少标题`);
    }
    if (seenTaskIds.has(task.id)) {
      throw new Error(`任务 id 重复：${task.id}`);
    }
    seenTaskIds.add(task.id);
    const createdAt = asTimestamp(task.createdAt, Date.now());
    const completedAt = asNullableTimestamp(task.completedAt);
    return {
      id: task.id,
      listId: task.listId,
      title: task.title.trim().slice(0, 200),
      completed: Boolean(task.completed),
      createdAt,
      updatedAt: asTimestamp(
        task.updatedAt,
        Math.max(createdAt, completedAt ?? 0),
      ),
      completedAt,
      important: Boolean(task.important),
      dueDate: isDateKey(task.dueDate) ? task.dueDate : null,
      myDayDate: isDateKey(task.myDayDate) ? task.myDayDate : null,
      reminderAt: asNullableTimestamp(task.reminderAt),
      recurrence: normalizeRecurrence(task.recurrence),
    };
  });

  const tombstoneMap = new Map<string, Tombstone>();
  if (Array.isArray(source.tombstones)) {
    for (const item of source.tombstones) {
      if (!item || typeof item !== 'object') continue;
      const tombstone = item as Partial<Tombstone>;
      if (
        (tombstone.entity !== 'list' && tombstone.entity !== 'task') ||
        typeof tombstone.id !== 'string' ||
        typeof tombstone.deletedAt !== 'number'
      ) {
        continue;
      }
      tombstoneMap.set(`${tombstone.entity}:${tombstone.id}`, {
        entity: tombstone.entity,
        id: tombstone.id,
        deletedAt: tombstone.deletedAt,
      });
    }
  }

  // 备份中已被墓碑删除的记录不应再作为活动数据导入
  const listTombstones = new Set(
    [...tombstoneMap.values()]
      .filter((tombstone) => tombstone.entity === 'list')
      .map((tombstone) => tombstone.id),
  );
  const taskTombstones = new Set(
    [...tombstoneMap.values()]
      .filter((tombstone) => tombstone.entity === 'task')
      .map((tombstone) => tombstone.id),
  );
  const filteredLists = lists.filter((list) => !listTombstones.has(list.id));
  const filteredListIds = new Set(filteredLists.map((list) => list.id));
  const filteredTasks = tasks.filter(
    (task) => filteredListIds.has(task.listId) && !taskTombstones.has(task.id),
  );

  return {
    lists: filteredLists,
    tasks: filteredTasks,
    tombstones: [...tombstoneMap.values()],
  };
}
