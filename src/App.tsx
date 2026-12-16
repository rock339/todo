import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { ConfirmDialog } from './components/ConfirmDialog';
import { Sidebar } from './components/Sidebar';
import { SyncPanel } from './components/SyncPanel';
import { TaskDetail } from './components/TaskDetail';
import { TaskView, type TaskGroup } from './components/TaskView';
import {
  BellIcon,
  CalendarIcon,
  CloseIcon,
  ListIcon,
  StarIcon,
  SunIcon,
  UndoIcon,
} from './components/Icons';
import {
  addDays,
  formatLongDate,
  formatReminderLabel,
  todayKey,
} from './date';
import { useTodoStore, type TodoList, type TodoTask } from './store';
import type { Selection, SmartListId } from './smart';
import type { Recurrence } from './recurrence';
import type { BackupData } from './backup';
import { useSync } from './useSync';
import { loadSyncSession, type SyncSession } from './sync';

function useTodayKey(): string {
  const [today, setToday] = useState(todayKey);

  useEffect(() => {
    let timer = 0;

    const sync = () => setToday(todayKey());
    const schedule = () => {
      window.clearTimeout(timer);
      const now = new Date();
      const nextMidnight = new Date(
        now.getFullYear(),
        now.getMonth(),
        now.getDate() + 1,
        0,
        0,
        1,
        0,
      );
      timer = window.setTimeout(() => {
        sync();
        schedule();
      }, Math.max(1000, nextMidnight.getTime() - now.getTime()));
    };

    schedule();
    const onVisible = () => {
      if (document.visibilityState === 'visible') {
        sync();
        schedule();
      }
    };
    document.addEventListener('visibilitychange', onVisible);
    window.addEventListener('focus', onVisible);

    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
      window.removeEventListener('focus', onVisible);
    };
  }, []);

  return today;
}

type NotificationPermissionState = NotificationPermission | 'unsupported';

type ReminderAlert = {
  key: string;
  taskId: string;
  title: string;
  listName: string;
  timeLabel: string;
};

function useNow(intervalMs = 15000): number {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const sync = () => setNow(Date.now());
    const timer = window.setInterval(sync, intervalMs);
    document.addEventListener('visibilitychange', sync);
    window.addEventListener('focus', sync);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', sync);
      window.removeEventListener('focus', sync);
    };
  }, [intervalMs]);

  return now;
}

function useReminderScheduler(tasks: TodoTask[], onDue: (task: TodoTask) => void) {
  const tasksRef = useRef(tasks);
  const onDueRef = useRef(onDue);

  useEffect(() => {
    tasksRef.current = tasks;
  }, [tasks]);

  useEffect(() => {
    onDueRef.current = onDue;
  }, [onDue]);

  useEffect(() => {
    let lastCheck = Date.now();
    const fired = new Map<string, number>();

    const check = () => {
      const current = Date.now();
      for (const task of tasksRef.current) {
        if (task.completed || task.reminderAt === null) continue;
        const reminderAt = task.reminderAt;
        if (
          reminderAt > lastCheck &&
          reminderAt <= current &&
          fired.get(task.id) !== reminderAt
        ) {
          fired.set(task.id, reminderAt);
          onDueRef.current(task);
        }
      }
      lastCheck = current;
    };

    const timer = window.setInterval(check, 5000);
    const onVisible = () => {
      if (document.visibilityState === 'visible') check();
    };
    document.addEventListener('visibilitychange', onVisible);
    window.addEventListener('focus', onVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
      window.removeEventListener('focus', onVisible);
    };
  }, []);
}

type ViewData = {
  key: string;
  eyebrow: string;
  title: string;
  subtitle: string;
  color: string;
  icon: ReactNode;
  groups: TaskGroup[];
  completedTasks: TodoTask[];
  showListName: boolean;
  emptyTitle: string;
  emptyDescription: string;
  composer?: {
    placeholder: string;
    onAdd: (title: string) => void;
  };
};

function splitTasks(input: TodoTask[]) {
  return {
    active: input
      .filter((task) => !task.completed)
      .sort((a, b) => a.createdAt - b.createdAt),
    completed: input
      .filter((task) => task.completed)
      .sort((a, b) => (b.completedAt ?? b.createdAt) - (a.completedAt ?? a.createdAt)),
  };
}

export default function App({ siteName = 'To Do' }: { siteName?: string } = {}) {
  const [initialSession] = useState<SyncSession | null>(() => loadSyncSession());
  const [accountEmail, setAccountEmail] = useState<string | null>(
    () => initialSession?.email ?? null,
  );
  const {
    state,
    storageError,
    recoveredFromCorruption,
    storageReady,
    addList,
    renameList,
    deleteList,
    addTask,
    toggleTask,
    deleteTask,
    restoreTask,
    toggleImportant,
    setDueDate,
    setReminder,
    setRecurrence,
    toggleMyDay,
    clearMyDayBefore,
    applySyncSuccess,
    replaceAll,
  } = useTodoStore(accountEmail, !!initialSession?.email);
  const { lists, tasks } = state;
  const today = useTodayKey();
  const now = useNow();

  const [selection, setSelection] = useState<Selection>(() =>
    state.lists.length > 0
      ? { kind: 'list', id: state.lists[0].id }
      : { kind: 'smart', id: 'myday' },
  );
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [syncPanelOpen, setSyncPanelOpen] = useState(false);
  const [creatingList, setCreatingList] = useState(lists.length === 0);
  const [pendingDelete, setPendingDelete] = useState<TodoList | null>(null);
  const [deletedTask, setDeletedTask] = useState<TodoTask | null>(null);
  const [detailTaskId, setDetailTaskId] = useState<string | null>(null);
  const [notificationPermission, setNotificationPermission] =
    useState<NotificationPermissionState>(() =>
      typeof window !== 'undefined' && 'Notification' in window
        ? Notification.permission
        : 'unsupported',
    );
  const [reminderAlert, setReminderAlert] = useState<ReminderAlert | null>(null);

  const sync = useSync(
    state,
    { applySyncSuccess },
    storageReady,
    accountEmail,
  );

  useEffect(() => {
    const nextEmail = sync.session?.email ?? null;
    setAccountEmail((current) => {
      const normalizedCurrent = current?.trim().toLowerCase() ?? null;
      const normalizedNext = nextEmail?.trim().toLowerCase() || null;
      return normalizedCurrent === normalizedNext ? current : nextEmail;
    });
  }, [sync.session?.email]);

  const previousAccountEmailRef = useRef(accountEmail);
  useEffect(() => {
    if (previousAccountEmailRef.current === accountEmail) return;
    previousAccountEmailRef.current = accountEmail;
    setDeletedTask(null);
    setDetailTaskId(null);
    setReminderAlert(null);
    setPendingDelete(null);
    setSidebarOpen(false);
    setSelection({ kind: 'smart', id: 'myday' });
    setCreatingList(true);
  }, [accountEmail]);

  useEffect(() => {
    if (selection.kind === 'list' && !lists.some((list) => list.id === selection.id)) {
      setSelection(
        lists.length > 0
          ? { kind: 'list', id: lists[0].id }
          : { kind: 'smart', id: 'myday' },
      );
    }
  }, [lists, selection]);

  useEffect(() => {
    if (storageReady) clearMyDayBefore(today);
  }, [today, clearMyDayBefore, storageReady]);

  useEffect(() => {
    if (detailTaskId && !tasks.some((task) => task.id === detailTaskId)) {
      setDetailTaskId(null);
    }
  }, [tasks, detailTaskId]);

  useEffect(() => {
    if (!deletedTask) return;
    const timer = window.setTimeout(() => setDeletedTask(null), 5000);
    return () => window.clearTimeout(timer);
  }, [deletedTask]);

  useEffect(() => {
    if (!reminderAlert) return;
    const timer = window.setTimeout(() => setReminderAlert(null), 20000);
    return () => window.clearTimeout(timer);
  }, [reminderAlert]);

  const counts = useMemo(() => {
    const result: Record<string, number> = {};
    for (const task of tasks) {
      if (!task.completed) result[task.listId] = (result[task.listId] ?? 0) + 1;
    }
    return result;
  }, [tasks]);

  const smartCounts = useMemo<Record<SmartListId, number>>(
    () => ({
      myday: tasks.filter((task) => !task.completed && task.myDayDate === today).length,
      important: tasks.filter((task) => !task.completed && task.important).length,
      planned: tasks.filter((task) => !task.completed && task.dueDate !== null).length,
    }),
    [tasks, today],
  );

  const listsById = useMemo(() => {
    const result: Record<string, TodoList> = {};
    for (const list of lists) result[list.id] = list;
    return result;
  }, [lists]);

  const requestNotificationPermission = async () => {
    if (typeof window === 'undefined' || !('Notification' in window)) {
      setNotificationPermission('unsupported');
      return;
    }
    if (Notification.permission !== 'default') {
      setNotificationPermission(Notification.permission);
      return;
    }
    try {
      const result = await Notification.requestPermission();
      setNotificationPermission(result);
    } catch {
      setNotificationPermission('unsupported');
    }
  };

  const handleSetReminder = (taskId: string, reminderAt: number | null) => {
    setReminder(taskId, reminderAt);
    if (reminderAt !== null) {
      void requestNotificationPermission();
    }
  };

  const handleSetRecurrence = (taskId: string, recurrence: Recurrence | null) => {
    setRecurrence(taskId, recurrence);
    if (recurrence) {
      const target = tasks.find((task) => task.id === taskId);
      if (target && !target.dueDate) setDueDate(taskId, today);
    }
  };

  const handleReminderDue = (task: TodoTask) => {
    if (task.reminderAt === null) return;
    const listName = listsById[task.listId]?.name ?? '任务';
    const timeLabel = formatReminderLabel(task.reminderAt, today);
    setReminderAlert({
      key: `${task.id}:${task.reminderAt}`,
      taskId: task.id,
      title: task.title,
      listName,
      timeLabel,
    });

    if (
      typeof window !== 'undefined' &&
      'Notification' in window &&
      Notification.permission === 'granted'
    ) {
      try {
        const notification = new Notification(`提醒：${task.title}`, {
          body: `${listName} · ${timeLabel}`,
          tag: `todo-reminder-${task.id}`,
        });
        notification.onclick = () => {
          window.focus();
          setDetailTaskId(task.id);
          notification.close();
        };
      } catch {
        // 系统通知失败时，页面内提醒仍然可见
      }
    }
  };

  useReminderScheduler(storageReady ? tasks : [], handleReminderDue);

  const view: ViewData = (() => {
    if (selection.kind === 'list') {
      const list = lists.find((item) => item.id === selection.id);
      if (list) {
        const listTasks = tasks.filter((task) => task.listId === list.id);
        const { active, completed } = splitTasks(listTasks);
        return {
          key: `list:${list.id}`,
          eyebrow: '清单',
          title: list.name,
          subtitle: `${listTasks.length} 个任务${
            completed.length > 0 ? ` · ${completed.length} 个已完成` : ''
          }`,
          color: list.color,
          icon: <ListIcon />,
          groups: [{ id: 'active', tasks: active }],
          completedTasks: completed,
          showListName: false,
          emptyTitle: `「${list.name}」还没有任务`,
          emptyDescription: '在上方输入框写下第一件事，按 Enter 即可保存。',
          composer: {
            placeholder: '添加任务',
            onAdd: (title) => addTask(list.id, title),
          },
        };
      }
    }

    const smartId: SmartListId = selection.kind === 'smart' ? selection.id : 'myday';

    if (smartId === 'important') {
      const importantTasks = tasks.filter((task) => task.important);
      const { active, completed } = splitTasks(importantTasks);
      return {
        key: 'smart:important',
        eyebrow: '智能清单',
        title: '重要',
        subtitle: `${active.length} 个任务`,
        color: '#b7791f',
        icon: <StarIcon filled />,
        groups: [{ id: 'important', tasks: active }],
        completedTasks: completed,
        showListName: true,
        emptyTitle: '还没有重要任务',
        emptyDescription: '点击任意任务旁的星标，把重要的事集中到这里。',
      };
    }

    if (smartId === 'planned') {
      const dueTasks = tasks.filter((task) => task.dueDate !== null);
      const tomorrow = addDays(today, 1);
      const active = dueTasks.filter((task) => !task.completed);
      const completed = splitTasks(dueTasks).completed;
      const sortByDue = (a: TodoTask, b: TodoTask) => {
        const compared = (a.dueDate ?? '').localeCompare(b.dueDate ?? '');
        return compared !== 0 ? compared : a.createdAt - b.createdAt;
      };
      const groups: TaskGroup[] = [
        {
          id: 'earlier',
          title: '更早',
          overdue: true,
          tasks: active.filter((task) => (task.dueDate ?? '') < today).sort(sortByDue),
        },
        {
          id: 'today',
          title: '今天',
          tasks: active.filter((task) => task.dueDate === today).sort(sortByDue),
        },
        {
          id: 'tomorrow',
          title: '明天',
          tasks: active.filter((task) => task.dueDate === tomorrow).sort(sortByDue),
        },
        {
          id: 'later',
          title: '更晚',
          tasks: active.filter((task) => (task.dueDate ?? '') > tomorrow).sort(sortByDue),
        },
      ].filter((group) => group.tasks.length > 0);
      const overdueCount = active.filter((task) => (task.dueDate ?? '') < today).length;

      return {
        key: 'smart:planned',
        eyebrow: '智能清单',
        title: '计划内',
        subtitle: `${active.length} 个任务${
          overdueCount > 0 ? ` · ${overdueCount} 个已逾期` : ''
        }`,
        color: '#0f7b8a',
        icon: <CalendarIcon />,
        groups,
        completedTasks: completed,
        showListName: true,
        emptyTitle: '计划内还没有任务',
        emptyDescription: '打开任务详情，设置截止日期后，任务会按日期出现在这里。',
      };
    }

    const myDayTasks = tasks.filter((task) => task.myDayDate === today);
    const { active, completed } = splitTasks(myDayTasks);
    return {
      key: 'smart:myday',
      eyebrow: '智能清单',
      title: '我的一天',
      subtitle: `${formatLongDate(today)} · ${active.length} 个任务`,
      color: '#2564cf',
      icon: <SunIcon filled />,
      groups: [{ id: 'myday', tasks: active }],
      completedTasks: completed,
      showListName: true,
      emptyTitle: '今天还没有任务',
      emptyDescription:
        lists.length > 0
          ? '在清单中点击任务旁的太阳图标，把今天要做的事加入「我的一天」。'
          : '先在左侧新建一个清单，再添加任务。',
    };
  })();

  const detailTask = detailTaskId
    ? tasks.find((task) => task.id === detailTaskId) ?? null
    : null;
  const detailList = detailTask ? listsById[detailTask.listId] : undefined;

  const handleCreateList = (name: string) => {
    const id = addList(name);
    setSelection({ kind: 'list', id });
    setCreatingList(false);
    setSidebarOpen(false);
  };

  const handleConfirmDeleteList = () => {
    if (!pendingDelete) return;
    deleteList(pendingDelete.id);
    setPendingDelete(null);
  };

  const handleDeleteTask = (task: TodoTask) => {
    deleteTask(task.id);
    setDeletedTask(task);
  };

  const handleUndoDelete = () => {
    if (!deletedTask) return;
    if (lists.some((list) => list.id === deletedTask.listId)) {
      restoreTask(deletedTask);
    }
    setDeletedTask(null);
  };

  const handleImport = (backup: BackupData) => {
    replaceAll(backup.lists, backup.tasks, backup.tombstones);
    setDeletedTask(null);
    setPendingDelete(null);
  };

  if (!storageReady) {
    return (
      <main className="app-loading" aria-live="polite">
        正在切换账号数据…
      </main>
    );
  }

  return (
    <div className={`app${sidebarOpen ? ' sidebar-open' : ''}`}>
      <Sidebar
        lists={lists}
        selection={selection}
        counts={counts}
        smartCounts={smartCounts}
        syncStatus={sync.status}
        syncEmail={sync.session?.email ?? null}
        pendingCount={sync.pendingCount}
        brandName={siteName}
        isAdmin={sync.session?.role === 'admin'}
        onOpenSync={() => setSyncPanelOpen(true)}
        open={sidebarOpen}
        creating={creatingList}
        onCreatingChange={setCreatingList}
        onSelect={(id) => {
          setSelection({ kind: 'list', id });
          setSidebarOpen(false);
        }}
        onSelectSmart={(id) => {
          setSelection({ kind: 'smart', id });
          setSidebarOpen(false);
        }}
        onCreate={handleCreateList}
        onRename={renameList}
        onDelete={(list) => setPendingDelete(list)}
        onClose={() => setSidebarOpen(false)}
      />

      <button
        type="button"
        className="sidebar-backdrop"
        aria-label="关闭清单导航"
        tabIndex={-1}
        onClick={() => setSidebarOpen(false)}
      />

      <main className="main">
        {storageError && (
          <div className="storage-alert" role="alert">
            无法写入浏览器本地存储，刷新后数据可能丢失。
          </div>
        )}

        {recoveredFromCorruption && (
          <div className="storage-alert" role="alert">
            本地数据无法解析，已保留原始副本后再以空白数据启动；可在同步面板导出当前数据，或从浏览器存储的
            corrupt 备份中恢复。
          </div>
        )}

        <TaskView
          key={view.key}
          eyebrow={view.eyebrow}
          title={view.title}
          subtitle={view.subtitle}
          color={view.color}
          icon={view.icon}
          groups={view.groups}
          completedTasks={view.completedTasks}
          listsById={listsById}
          showListName={view.showListName}
          today={today}
          now={now}
          emptyTitle={view.emptyTitle}
          emptyDescription={view.emptyDescription}
          composer={view.composer}
          onToggleTask={toggleTask}
          onDeleteTask={handleDeleteTask}
          onToggleImportant={toggleImportant}
          onToggleMyDay={(task) => toggleMyDay(task.id, today)}
          onOpenTask={(task) => setDetailTaskId(task.id)}
          onOpenSidebar={() => setSidebarOpen(true)}
        />
      </main>

      {pendingDelete && (
        <ConfirmDialog
          list={pendingDelete}
          taskCount={tasks.filter((task) => task.listId === pendingDelete.id).length}
          onCancel={() => setPendingDelete(null)}
          onConfirm={handleConfirmDeleteList}
        />
      )}

      {detailTask && detailList && (
        <TaskDetail
          task={detailTask}
          list={detailList}
          today={today}
          now={now}
          notificationPermission={notificationPermission}
          onClose={() => setDetailTaskId(null)}
          onToggleImportant={() => toggleImportant(detailTask.id)}
          onToggleMyDay={() => toggleMyDay(detailTask.id, today)}
          onSetDueDate={(dueDate) => setDueDate(detailTask.id, dueDate)}
          onSetReminder={(reminderAt) => handleSetReminder(detailTask.id, reminderAt)}
          onSetRecurrence={(recurrence) => handleSetRecurrence(detailTask.id, recurrence)}
          onDelete={() => {
            handleDeleteTask(detailTask);
            setDetailTaskId(null);
          }}
        />
      )}

      {syncPanelOpen && (
        <SyncPanel
          session={sync.session}
          status={sync.status}
          pendingCount={sync.pendingCount}
          lastSyncAt={sync.lastSyncAt}
          syncing={sync.syncing}
          authBusy={sync.authBusy}
          error={sync.error}
          online={sync.online}
          data={{
            lists: state.lists,
            tasks: state.tasks,
            tombstones: state.tombstones,
          }}
          onClose={() => setSyncPanelOpen(false)}
          onLogin={sync.login}
          onRegister={sync.register}
          onLogout={sync.logout}
          onSyncNow={() => void sync.syncNow()}
          onImport={handleImport}
          onClearError={sync.clearError}
        />
      )}

      {reminderAlert && (
        <div
          className="reminder-alert"
          role="alert"
          aria-live="assertive"
          key={reminderAlert.key}
        >
          <span className="reminder-alert-icon" aria-hidden="true">
            <BellIcon />
          </span>
          <div className="reminder-alert-content">
            <span className="reminder-alert-eyebrow">
              提醒 · {reminderAlert.listName} · {reminderAlert.timeLabel}
            </span>
            <span className="reminder-alert-title">{reminderAlert.title}</span>
          </div>
          <div className="reminder-alert-actions">
            <button
              type="button"
              className="reminder-alert-view"
              onClick={() => {
                setDetailTaskId(reminderAlert.taskId);
                setReminderAlert(null);
              }}
            >
              查看
            </button>
            <button
              type="button"
              className="icon-button"
              aria-label="关闭提醒"
              onClick={() => setReminderAlert(null)}
            >
              <CloseIcon />
            </button>
          </div>
        </div>
      )}

      {deletedTask && (
        <div className="toast" role="status" aria-live="polite">
          <span className="toast-text">已删除「{deletedTask.title}」</span>
          <button type="button" className="toast-undo" onClick={handleUndoDelete}>
            <UndoIcon />
            撤销
          </button>
        </div>
      )}
    </div>
  );
}
