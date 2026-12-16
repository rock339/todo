import { useEffect, useMemo, useReducer, useState } from 'react';
import { combineDateTime, isDateKey, toDateKey, toDateTimeParts, todayKey } from './date';
import {
  anchorRecurrence,
  nextOccurrenceDate,
  normalizeRecurrence,
  type Recurrence,
} from './recurrence';

export type TodoList = {
  id: string;
  name: string;
  color: string;
  createdAt: number;
  updatedAt: number;
};

export type TodoTask = {
  id: string;
  listId: string;
  title: string;
  completed: boolean;
  createdAt: number;
  updatedAt: number;
  completedAt: number | null;
  important: boolean;
  dueDate: string | null;
  myDayDate: string | null;
  reminderAt: number | null;
  recurrence: Recurrence | null;
};

export type Tombstone = {
  entity: 'list' | 'task';
  id: string;
  deletedAt: number;
};

export type PendingSnapshot = {
  key: string;
  revision: number;
};

export type TodoState = {
  lists: TodoList[];
  tasks: TodoTask[];
  tombstones: Tombstone[];
  pending: Record<string, number>;
  changeSeq: number;
};

export const LIST_COLORS = [
  '#2564cf',
  '#0f7b8a',
  '#498205',
  '#986f0b',
  '#ca5010',
  '#8764b8',
  '#c239b3',
  '#a4262c',
] as const;

export const GUEST_TODO_STORAGE_KEY = 'microsoft-todo-web:v4';
const STORAGE_CORRUPT_SUFFIX = ':corrupt:';
const LEGACY_STORAGE_KEYS = [
  'microsoft-todo-web:v3',
  'microsoft-todo-web:v2',
  'microsoft-todo-web:v1',
];

export function normalizeAccountEmail(accountEmail?: string | null): string | null {
  const email = accountEmail?.trim().toLowerCase();
  return email || null;
}

export function todoStorageKey(accountEmail?: string | null): string {
  const email = normalizeAccountEmail(accountEmail);
  if (!email) return GUEST_TODO_STORAGE_KEY;
  return `${GUEST_TODO_STORAGE_KEY}:account:${encodeURIComponent(email)}`;
}

export function pendingKey(entity: 'list' | 'task', id: string): string {
  return `${entity}:${id}`;
}

function uid(prefix: string): string {
  const random =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  return `${prefix}_${random}`;
}

function createSeed(): TodoState {
  const listId = uid('list');
  const now = Date.now();
  const today = todayKey();
  const base = {
    listId,
    completed: false,
    completedAt: null,
    important: false,
    dueDate: null,
    myDayDate: null,
    reminderAt: null,
    recurrence: null,
  };
  return {
    lists: [{ id: listId, name: '任务', color: LIST_COLORS[0], createdAt: now, updatedAt: now }],
    tasks: [
      {
        ...base,
        id: uid('task'),
        title: '点击任务左侧的圆圈，标记为已完成',
        createdAt: now - 4000,
        updatedAt: now - 4000,
      },
      {
        ...base,
        id: uid('task'),
        title: '点击任务标题，设置截止日期或加入我的一天',
        createdAt: now - 3000,
        updatedAt: now - 3000,
        dueDate: today,
        myDayDate: today,
      },
      {
        ...base,
        id: uid('task'),
        title: '点击星标，把要紧的事集中到「重要」',
        createdAt: now - 2000,
        updatedAt: now - 2000,
        important: true,
      },
      {
        ...base,
        id: uid('task'),
        title: '用左侧「新建清单」整理不同的项目',
        createdAt: now - 1000,
        updatedAt: now - 1000,
      },
    ],
    tombstones: [],
    pending: {},
    changeSeq: 0,
  };
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim().length > 0;
}

function emptyState(): TodoState {
  return { lists: [], tasks: [], tombstones: [], pending: {}, changeSeq: 0 };
}

function normalizeState(raw: string): TodoState {
  const parsed = JSON.parse(raw) as Partial<TodoState> | null;
  if (!parsed || !Array.isArray(parsed.lists) || !Array.isArray(parsed.tasks)) {
    // 结构不认识：抛出去让调用方备份原始数据，不能直接当"空数据"覆盖掉。
    throw new Error('unknown state shape');
  }

  const lists: TodoList[] = parsed.lists
    .filter(
      (list): list is TodoList =>
        !!list &&
        typeof list.id === 'string' &&
        isNonEmptyString(list.name) &&
        typeof list.color === 'string',
    )
    .map((list) => {
      const createdAt = typeof list.createdAt === 'number' ? list.createdAt : Date.now();
      return {
        id: list.id,
        name: list.name.trim(),
        color: list.color,
        createdAt,
        updatedAt:
          typeof list.updatedAt === 'number' ? list.updatedAt : createdAt,
      };
    });

  const listIds = new Set(lists.map((list) => list.id));
  const tasks: TodoTask[] = parsed.tasks
    .filter(
      (task): task is TodoTask =>
        !!task &&
        typeof task.id === 'string' &&
        typeof task.listId === 'string' &&
        listIds.has(task.listId) &&
        isNonEmptyString(task.title),
    )
    .map((task) => {
      const createdAt = typeof task.createdAt === 'number' ? task.createdAt : Date.now();
      const completedAt =
        typeof task.completedAt === 'number' ? task.completedAt : null;
      return {
        id: task.id,
        listId: task.listId,
        title: task.title.trim(),
        completed: Boolean(task.completed),
        createdAt,
        updatedAt:
          typeof task.updatedAt === 'number'
            ? task.updatedAt
            : Math.max(createdAt, completedAt ?? 0),
        completedAt,
        important: Boolean(task.important),
        dueDate: isDateKey(task.dueDate) ? task.dueDate : null,
        myDayDate: isDateKey(task.myDayDate) ? task.myDayDate : null,
        reminderAt:
          typeof task.reminderAt === 'number' && Number.isFinite(task.reminderAt)
            ? task.reminderAt
            : null,
        recurrence: normalizeRecurrence(task.recurrence),
      };
    });

  const taskIds = new Set(tasks.map((task) => task.id));
  const tombstones: Tombstone[] = Array.isArray(parsed.tombstones)
    ? parsed.tombstones
        .filter(
          (tombstone): tombstone is Tombstone =>
            !!tombstone &&
            (tombstone.entity === 'list' || tombstone.entity === 'task') &&
            typeof tombstone.id === 'string' &&
            typeof tombstone.deletedAt === 'number',
        )
        .map((tombstone) => ({
          entity: tombstone.entity,
          id: tombstone.id,
          deletedAt: tombstone.deletedAt,
        }))
    : [];

  const pending: Record<string, number> = {};
  if (parsed.pending && typeof parsed.pending === 'object') {
    const validKeys = new Set<string>([
      ...lists.map((list) => pendingKey('list', list.id)),
      ...tasks.map((task) => pendingKey('task', task.id)),
      ...tombstones.map((tombstone) => pendingKey(tombstone.entity, tombstone.id)),
    ]);
    for (const [key, revision] of Object.entries(parsed.pending)) {
      if (
        validKeys.has(key) &&
        typeof revision === 'number' &&
        Number.isFinite(revision)
      ) {
        pending[key] = revision;
      }
    }
  }

  let changeSeq =
    typeof parsed.changeSeq === 'number' && Number.isFinite(parsed.changeSeq)
      ? Math.max(0, Math.floor(parsed.changeSeq))
      : 0;
  for (const revision of Object.values(pending)) {
    changeSeq = Math.max(changeSeq, revision);
  }

  if (taskIds.size === 0 && lists.length === 0 && tombstones.length === 0) {
    return emptyState();
  }

  return { lists, tasks, tombstones, pending, changeSeq };
}

export type LoadedState = {
  state: TodoState;
  storageKey: string;
  /** 本地存档无法解析时为 true：原始内容已备份到 <storageKey>:corrupt:* 。 */
  recoveredFromCorruption: boolean;
};

export type LoadStateOptions = {
  /** 仅允许启动时恢复的已有会话承接旧全局档，主动登录/注册不得读取。 */
  adoptLegacyGlobal?: boolean;
};

function backupCorruptState(storageKey: string, raw: string): boolean {
  try {
    window.localStorage.setItem(`${storageKey}${STORAGE_CORRUPT_SUFFIX}${Date.now()}`, raw);
    return true;
  } catch {
    return false;
  }
}

function markAllPending(state: TodoState): TodoState {
  const keys = [
    ...state.lists.map((list) => pendingKey('list', list.id)),
    ...state.tasks.map((task) => pendingKey('task', task.id)),
    ...state.tombstones.map((tombstone) => pendingKey(tombstone.entity, tombstone.id)),
  ];
  if (keys.length === 0) return state;
  const revision = Math.max(1, state.changeSeq);
  return {
    ...state,
    pending: Object.fromEntries(keys.map((key) => [key, revision])),
    changeSeq: revision,
  };
}

export function loadState(
  accountEmail?: string | null,
  options: LoadStateOptions = {},
): LoadedState {
  const storageKey = todoStorageKey(accountEmail);
  const isGuest = !normalizeAccountEmail(accountEmail);
  let raw: string | null = null;
  try {
    const current = window.localStorage.getItem(storageKey);
    if (current) {
      raw = current;
      return {
        state: normalizeState(current),
        storageKey,
        recoveredFromCorruption: false,
      };
    }

    // 账号没有自己的存档时必须从空白开始，不能回退到游客或其他账号。
    if (!isGuest && !options.adoptLegacyGlobal) {
      return { state: emptyState(), storageKey, recoveredFromCorruption: false };
    }

    let legacyRaw: string | null = null;
    if (isGuest && storageKey === GUEST_TODO_STORAGE_KEY) {
      // 当前 v4 键已经在上面读取；这里只处理 v1-v3。
      for (const key of LEGACY_STORAGE_KEYS) {
        legacyRaw = window.localStorage.getItem(key);
        if (legacyRaw) break;
      }
    } else if (!isGuest && options.adoptLegacyGlobal) {
      // 一次性迁移启动前的全局数据，避免老用户升级后看起来丢数据。
      legacyRaw = window.localStorage.getItem(GUEST_TODO_STORAGE_KEY);
    }
    if (!legacyRaw) {
      return {
        state: isGuest ? createSeed() : emptyState(),
        storageKey,
        recoveredFromCorruption: false,
      };
    }
    raw = legacyRaw;

    const migrated = normalizeState(legacyRaw);
    return {
      state: markAllPending(migrated),
      storageKey,
      recoveredFromCorruption: false,
    };
  } catch {
    // 解析失败：先备份原始字节，再以安全的初始空间启动。
    const backedUp = raw ? backupCorruptState(storageKey, raw) : false;
    return {
      state: isGuest ? createSeed() : emptyState(),
      storageKey,
      recoveredFromCorruption: backedUp,
    };
  }
}

function touchAt(previous: number, at: number): number {
  return Math.max(at, previous + 1);
}

function addPending(
  state: TodoState,
  keys: string[],
): Pick<TodoState, 'pending' | 'changeSeq'> {
  if (keys.length === 0) {
    return { pending: state.pending, changeSeq: state.changeSeq };
  }
  const revision = state.changeSeq + 1;
  const pending = { ...state.pending };
  for (const key of keys) pending[key] = revision;
  return { pending, changeSeq: revision };
}

function upsertTombstone(tombstones: Tombstone[], next: Tombstone): Tombstone[] {
  const filtered = tombstones.filter(
    (tombstone) =>
      !(tombstone.entity === next.entity && tombstone.id === next.id),
  );
  return [...filtered, next];
}

export type TodoAction =
  | { type: 'list/add'; list: TodoList }
  | { type: 'list/rename'; id: string; name: string; at: number }
  | { type: 'list/delete'; id: string; at: number }
  | { type: 'task/add'; task: TodoTask }
  | { type: 'task/toggle'; id: string; completedAt: number; instanceId: string }
  | { type: 'task/delete'; id: string; at: number }
  | { type: 'task/restore'; task: TodoTask; at: number }
  | { type: 'task/toggleImportant'; id: string; at: number }
  | { type: 'task/setDueDate'; id: string; dueDate: string | null; at: number }
  | { type: 'task/setReminder'; id: string; reminderAt: number | null; at: number }
  | {
      type: 'task/setRecurrence';
      id: string;
      recurrence: Recurrence | null;
      at: number;
    }
  | { type: 'task/toggleMyDay'; id: string; date: string; at: number }
  | { type: 'myday/clearBefore'; date: string; at: number }
  | { type: 'sync/enqueueAll' }
  | {
      type: 'sync/success';
      lists: TodoList[];
      tasks: TodoTask[];
      tombstones: Tombstone[];
      snapshot: PendingSnapshot[];
    }
  | {
      type: 'data/replace';
      lists: TodoList[];
      tasks: TodoTask[];
      tombstones: Tombstone[];
      at: number;
    };

export function todoReducer(state: TodoState, action: TodoAction): TodoState {
  switch (action.type) {
    case 'list/add': {
      const pending = addPending(state, [pendingKey('list', action.list.id)]);
      return { ...state, ...pending, lists: [...state.lists, action.list] };
    }
    case 'list/rename': {
      const list = state.lists.find((item) => item.id === action.id);
      if (!list) return state;
      const name = action.name.trim();
      if (!name || name === list.name) return state;
      const pending = addPending(state, [pendingKey('list', list.id)]);
      return {
        ...state,
        ...pending,
        lists: state.lists.map((item) =>
          item.id === list.id
            ? { ...item, name, updatedAt: touchAt(item.updatedAt, action.at) }
            : item,
        ),
      };
    }
    case 'list/delete': {
      const list = state.lists.find((item) => item.id === action.id);
      if (!list) return state;
      const removedTasks = state.tasks.filter((task) => task.listId === list.id);
      const deletedAt = touchAt(list.updatedAt, action.at);
      let tombstones = upsertTombstone(state.tombstones, {
        entity: 'list',
        id: list.id,
        deletedAt,
      });
      for (const task of removedTasks) {
        tombstones = upsertTombstone(tombstones, {
          entity: 'task',
          id: task.id,
          deletedAt: touchAt(task.updatedAt, action.at),
        });
      }
      const keys = [
        pendingKey('list', list.id),
        ...removedTasks.map((task) => pendingKey('task', task.id)),
      ];
      const pending = addPending(state, keys);
      return {
        ...state,
        ...pending,
        lists: state.lists.filter((item) => item.id !== list.id),
        tasks: state.tasks.filter((task) => task.listId !== list.id),
        tombstones,
      };
    }
    case 'task/add': {
      const pending = addPending(state, [pendingKey('task', action.task.id)]);
      return { ...state, ...pending, tasks: [...state.tasks, action.task] };
    }
    case 'task/toggle': {
      const target = state.tasks.find((task) => task.id === action.id);
      if (!target) return state;

      if (target.completed) {
        const pending = addPending(state, [pendingKey('task', target.id)]);
        return {
          ...state,
          ...pending,
          tasks: state.tasks.map((task) =>
            task.id === target.id
              ? {
                  ...task,
                  completed: false,
                  completedAt: null,
                  updatedAt: touchAt(task.updatedAt, action.completedAt),
                }
              : task,
          ),
        };
      }

      if (!target.recurrence) {
        const pending = addPending(state, [pendingKey('task', target.id)]);
        return {
          ...state,
          ...pending,
          tasks: state.tasks.map((task) =>
            task.id === target.id
              ? {
                  ...task,
                  completed: true,
                  completedAt: action.completedAt,
                  updatedAt: touchAt(task.updatedAt, action.completedAt),
                }
              : task,
          ),
        };
      }

      const baseDueDate =
        target.dueDate ?? toDateKey(new Date(action.completedAt));
      // 把本次的"日"固化为锚点，避免 1/31→2/28→3/28 的月末漂移。
      const rule = anchorRecurrence(target.recurrence, baseDueDate) ?? target.recurrence;
      const nextDueDate = nextOccurrenceDate(baseDueDate, rule);
      const reminderTime =
        target.reminderAt !== null ? toDateTimeParts(target.reminderAt).time : null;
      const nextReminderAt = reminderTime
        ? combineDateTime(nextDueDate, reminderTime)
        : null;
      const updatedAt = touchAt(target.updatedAt, action.completedAt);
      const completedInstance: TodoTask = {
        ...target,
        id: action.instanceId,
        completed: true,
        completedAt: action.completedAt,
        updatedAt: action.completedAt,
        recurrence: null,
      };
      const pending = addPending(state, [
        pendingKey('task', target.id),
        pendingKey('task', completedInstance.id),
      ]);
      return {
        ...state,
        ...pending,
        tasks: [
          ...state.tasks.map((task) =>
            task.id === target.id
              ? {
                  ...task,
                  completed: false,
                  completedAt: null,
                  dueDate: nextDueDate,
                  reminderAt: nextReminderAt,
                  recurrence: rule,
                  updatedAt,
                }
              : task,
          ),
          completedInstance,
        ],
      };
    }
    case 'task/delete': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const tombstones = upsertTombstone(state.tombstones, {
        entity: 'task',
        id: task.id,
        deletedAt: touchAt(task.updatedAt, action.at),
      });
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.filter((item) => item.id !== task.id),
        tombstones,
      };
    }
    case 'task/restore': {
      const task = action.task;
      const tombstones = state.tombstones.filter(
        (tombstone) => !(tombstone.entity === 'task' && tombstone.id === task.id),
      );
      const updatedTask: TodoTask = {
        ...task,
        updatedAt: touchAt(task.updatedAt, action.at),
      };
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: [...state.tasks.filter((item) => item.id !== task.id), updatedTask],
        tombstones,
      };
    }
    case 'task/toggleImportant': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((item) =>
          item.id === task.id
            ? {
                ...item,
                important: !item.important,
                updatedAt: touchAt(item.updatedAt, action.at),
              }
            : item,
        ),
      };
    }
    case 'task/setDueDate': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((item) =>
          item.id === task.id
            ? {
                ...item,
                dueDate: action.dueDate,
                updatedAt: touchAt(item.updatedAt, action.at),
              }
            : item,
        ),
      };
    }
    case 'task/setReminder': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((item) =>
          item.id === task.id
            ? {
                ...item,
                reminderAt: action.reminderAt,
                updatedAt: touchAt(item.updatedAt, action.at),
              }
            : item,
        ),
      };
    }
    case 'task/setRecurrence': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((item) =>
          item.id === task.id
            ? {
                ...item,
                recurrence: action.recurrence,
                updatedAt: touchAt(item.updatedAt, action.at),
              }
            : item,
        ),
      };
    }
    case 'task/toggleMyDay': {
      const task = state.tasks.find((item) => item.id === action.id);
      if (!task) return state;
      const pending = addPending(state, [pendingKey('task', task.id)]);
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((item) =>
          item.id === task.id
            ? {
                ...item,
                myDayDate: item.myDayDate === action.date ? null : action.date,
                updatedAt: touchAt(item.updatedAt, action.at),
              }
            : item,
        ),
      };
    }
    case 'myday/clearBefore': {
      const staleTasks = state.tasks.filter(
        (task) => task.myDayDate !== null && task.myDayDate < action.date,
      );
      if (staleTasks.length === 0) return state;
      const keys = staleTasks.map((task) => pendingKey('task', task.id));
      const pending = addPending(state, keys);
      const staleIds = new Set(staleTasks.map((task) => task.id));
      return {
        ...state,
        ...pending,
        tasks: state.tasks.map((task) =>
          staleIds.has(task.id)
            ? {
                ...task,
                myDayDate: null,
                updatedAt: touchAt(task.updatedAt, action.at),
              }
            : task,
        ),
      };
    }
    case 'sync/enqueueAll': {
      const keys = [
        ...state.lists.map((list) => pendingKey('list', list.id)),
        ...state.tasks.map((task) => pendingKey('task', task.id)),
        ...state.tombstones.map((tombstone) =>
          pendingKey(tombstone.entity, tombstone.id),
        ),
      ];
      if (keys.length === 0) return state;
      const pending = addPending(state, keys);
      return { ...state, ...pending };
    }
    case 'sync/success': {
      const pending = { ...state.pending };
      const protectedKeys = new Set<string>();
      for (const entry of action.snapshot) {
        if (pending[entry.key] === entry.revision) {
          delete pending[entry.key];
        } else if (pending[entry.key] !== undefined) {
          protectedKeys.add(entry.key);
        }
      }
      for (const key of Object.keys(pending)) protectedKeys.add(key);

      const lists = new Map(state.lists.map((list) => [list.id, list]));
      const tasks = new Map(state.tasks.map((task) => [task.id, task]));
      const tombstones = new Map(
        state.tombstones.map((tombstone) => [
          pendingKey(tombstone.entity, tombstone.id),
          tombstone,
        ]),
      );

      for (const list of action.lists) {
        const key = pendingKey('list', list.id);
        if (protectedKeys.has(key)) continue;
        lists.set(list.id, list);
        tombstones.delete(key);
      }
      for (const task of action.tasks) {
        const key = pendingKey('task', task.id);
        if (protectedKeys.has(key)) continue;
        tasks.set(task.id, task);
        tombstones.delete(key);
      }
      for (const tombstone of action.tombstones) {
        const key = pendingKey(tombstone.entity, tombstone.id);
        if (protectedKeys.has(key)) continue;
        tombstones.set(key, tombstone);
        if (tombstone.entity === 'list') {
          lists.delete(tombstone.id);
        } else {
          tasks.delete(tombstone.id);
        }
      }

      const listIds = new Set(lists.keys());
      const deletedAtFallback = Date.now();
      for (const [id, task] of [...tasks]) {
        if (!listIds.has(task.listId)) {
          tasks.delete(id);
          const key = pendingKey('task', id);
          if (!protectedKeys.has(key)) {
            tombstones.set(key, {
              entity: 'task',
              id,
              deletedAt: touchAt(task.updatedAt, deletedAtFallback),
            });
          }
        }
      }

      const remainingTombstones = [...tombstones.values()];
      const existingKeys = new Set<string>([
        ...[...lists.keys()].map((id) => pendingKey('list', id)),
        ...[...tasks.keys()].map((id) => pendingKey('task', id)),
        ...remainingTombstones.map((tombstone) =>
          pendingKey(tombstone.entity, tombstone.id),
        ),
      ]);
      for (const key of Object.keys(pending)) {
        if (!existingKeys.has(key)) delete pending[key];
      }

      return {
        lists: [...lists.values()],
        tasks: [...tasks.values()],
        tombstones: remainingTombstones,
        pending,
        changeSeq: state.changeSeq,
      };
    }
    case 'data/replace': {
      const lists = action.lists.map((list) => ({
        ...list,
        updatedAt: Math.max(list.updatedAt, action.at),
      }));
      const tasks = action.tasks.map((task) => ({
        ...task,
        updatedAt: Math.max(task.updatedAt, action.at),
      }));
      const tombstones = action.tombstones.map((tombstone) => ({
        ...tombstone,
        deletedAt: Math.max(tombstone.deletedAt, action.at),
      }));
      const keys = [
        ...lists.map((list) => pendingKey('list', list.id)),
        ...tasks.map((task) => pendingKey('task', task.id)),
        ...tombstones.map((tombstone) =>
          pendingKey(tombstone.entity, tombstone.id),
        ),
      ];
      const pending = addPending(emptyState(), keys);
      return {
        lists,
        tasks,
        tombstones,
        pending: pending.pending,
        changeSeq: pending.changeSeq,
      };
    }
    default:
      return state;
  }
}

export function nextListColor(listCount: number): string {
  return LIST_COLORS[listCount % LIST_COLORS.length];
}

export function useTodoStore(
  accountEmail?: string | null,
  adoptLegacyGlobal = false,
) {
  const identity = normalizeAccountEmail(accountEmail);
  const expectedStorageKey = todoStorageKey(identity);
  const [initialLoaded] = useState<LoadedState>(() =>
    loadState(identity, { adoptLegacyGlobal }),
  );
  const [space, dispatch] = useReducer(
    (current: LoadedState, action: TodoAction | { type: 'space/load'; loaded: LoadedState }) => {
      if (action.type === 'space/load') return action.loaded;
      return { ...current, state: todoReducer(current.state, action) };
    },
    initialLoaded,
  );
  const state = space.state;
  const [storageError, setStorageError] = useState(false);
  const storageReady = space.storageKey === expectedStorageKey;
  const recoveredFromCorruption = space.recoveredFromCorruption;

  useEffect(() => {
    if (storageReady) return;
    let next: LoadedState;
    try {
      window.localStorage.setItem(space.storageKey, JSON.stringify(state));
      next = loadState(identity);
    } catch {
      setStorageError(true);
      next = loadState(identity);
    }
    dispatch({ type: 'space/load', loaded: next });
  }, [identity, space.storageKey, state, storageReady]);

  useEffect(() => {
    if (!storageReady) return;
    try {
      window.localStorage.setItem(space.storageKey, JSON.stringify(state));
      setStorageError(false);
    } catch {
      setStorageError(true);
    }
  }, [space.storageKey, state, storageReady]);

  const actions = useMemo(
    () => ({
      addList(name: string): string {
        const id = uid('list');
        const now = Date.now();
        dispatch({
          type: 'list/add',
          list: {
            id,
            name: name.trim(),
            color: nextListColor(state.lists.length),
            createdAt: now,
            updatedAt: now,
          },
        });
        return id;
      },
      renameList(id: string, name: string) {
        const trimmed = name.trim();
        if (!trimmed) return;
        dispatch({ type: 'list/rename', id, name: trimmed, at: Date.now() });
      },
      deleteList(id: string) {
        dispatch({ type: 'list/delete', id, at: Date.now() });
      },
      addTask(listId: string, title: string) {
        const trimmed = title.trim();
        if (!trimmed) return;
        const now = Date.now();
        dispatch({
          type: 'task/add',
          task: {
            id: uid('task'),
            listId,
            title: trimmed,
            completed: false,
            createdAt: now,
            updatedAt: now,
            completedAt: null,
            important: false,
            dueDate: null,
            myDayDate: null,
            reminderAt: null,
            recurrence: null,
          },
        });
      },
      toggleTask(id: string) {
        dispatch({
          type: 'task/toggle',
          id,
          completedAt: Date.now(),
          instanceId: uid('task'),
        });
      },
      deleteTask(id: string) {
        dispatch({ type: 'task/delete', id, at: Date.now() });
      },
      restoreTask(task: TodoTask) {
        dispatch({ type: 'task/restore', task, at: Date.now() });
      },
      toggleImportant(id: string) {
        dispatch({ type: 'task/toggleImportant', id, at: Date.now() });
      },
      setDueDate(id: string, dueDate: string | null) {
        dispatch({ type: 'task/setDueDate', id, dueDate, at: Date.now() });
      },
      setReminder(id: string, reminderAt: number | null) {
        dispatch({ type: 'task/setReminder', id, reminderAt, at: Date.now() });
      },
      setRecurrence(id: string, recurrence: Recurrence | null) {
        dispatch({ type: 'task/setRecurrence', id, recurrence, at: Date.now() });
      },
      toggleMyDay(id: string, date: string) {
        dispatch({ type: 'task/toggleMyDay', id, date, at: Date.now() });
      },
      clearMyDayBefore(date: string) {
        dispatch({ type: 'myday/clearBefore', date, at: Date.now() });
      },
      enqueueAll() {
        dispatch({ type: 'sync/enqueueAll' });
      },
      applySyncSuccess(
        lists: TodoList[],
        tasks: TodoTask[],
        tombstones: Tombstone[],
        snapshot: PendingSnapshot[],
      ) {
        dispatch({ type: 'sync/success', lists, tasks, tombstones, snapshot });
      },
      replaceAll(lists: TodoList[], tasks: TodoTask[], tombstones: Tombstone[]) {
        dispatch({ type: 'data/replace', lists, tasks, tombstones, at: Date.now() });
      },
    }),
    [state.lists.length],
  );

  return { state, storageError, recoveredFromCorruption, storageReady, ...actions };
}
