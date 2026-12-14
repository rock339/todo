import { useRef, useState, type ReactNode } from 'react';
import { formatDueLabel, formatFullDateTime, formatReminderLabel } from '../date';
import { recurrenceLabel } from '../recurrence';
import type { TodoList, TodoTask } from '../store';
import {
  BellIcon,
  CalendarIcon,
  CheckIcon,
  ChevronIcon,
  MenuIcon,
  PlusIcon,
  RepeatIcon,
  StarIcon,
  SunIcon,
  TrashIcon,
} from './Icons';

export type TaskGroup = {
  id: string;
  title?: string;
  tasks: TodoTask[];
  overdue?: boolean;
};

type TaskViewProps = {
  eyebrow: string;
  title: string;
  subtitle: string;
  color: string;
  icon: ReactNode;
  groups: TaskGroup[];
  completedTasks: TodoTask[];
  listsById: Record<string, TodoList>;
  showListName: boolean;
  today: string;
  now: number;
  emptyTitle: string;
  emptyDescription: string;
  composer?: {
    placeholder: string;
    onAdd: (title: string) => void;
  };
  onToggleTask: (id: string) => void;
  onDeleteTask: (task: TodoTask) => void;
  onToggleImportant: (id: string) => void;
  onToggleMyDay: (task: TodoTask) => void;
  onOpenTask: (task: TodoTask) => void;
  onOpenSidebar: () => void;
};

function darken(hex: string, ratio: number): string {
  const value = hex.replace('#', '');
  const num = Number.parseInt(value, 16);
  if (Number.isNaN(num) || value.length !== 6) return hex;
  const channel = (shift: number) => {
    const part = (num >> shift) & 0xff;
    return Math.max(0, Math.round(part * (1 - ratio)))
      .toString(16)
      .padStart(2, '0');
  };
  return `#${channel(16)}${channel(8)}${channel(0)}`;
}

export function TaskView({
  eyebrow,
  title,
  subtitle,
  color,
  icon,
  groups,
  completedTasks,
  listsById,
  showListName,
  today,
  now,
  emptyTitle,
  emptyDescription,
  composer,
  onToggleTask,
  onDeleteTask,
  onToggleImportant,
  onToggleMyDay,
  onOpenTask,
  onOpenSidebar,
}: TaskViewProps) {
  const [completedOpen, setCompletedOpen] = useState(true);
  const activeCount = groups.reduce((sum, group) => sum + group.tasks.length, 0);
  const totalCount = activeCount + completedTasks.length;

  return (
    <div className="list-view">
      <header
        className="list-header"
        style={{
          backgroundColor: darken(color, 0.12),
        }}
      >
        <div className="list-header-inner">
          <div className="list-header-top">
            <button
              type="button"
              className="icon-button header-menu"
              onClick={onOpenSidebar}
              aria-label="打开清单导航"
            >
              <MenuIcon />
            </button>
            <span className="header-eyebrow">{eyebrow}</span>
          </div>
          <div className="list-header-main">
            <span className="header-glyph" aria-hidden="true">
              {icon}
            </span>
            <div className="header-titles">
              <h1>{title}</h1>
              <p>{subtitle}</p>
            </div>
          </div>
        </div>
      </header>

      <div className="list-body">
        <div className="list-content">
          {composer && (
            <TaskComposer
              accent={color}
              placeholder={composer.placeholder}
              onAdd={composer.onAdd}
            />
          )}

          {groups.map((group) =>
            group.tasks.length > 0 ? (
              <section className="task-group" key={group.id} data-group={group.id}>
                {group.title && (
                  <h2 className={`group-title${group.overdue ? ' is-overdue' : ''}`}>
                    {group.title}
                    <span className="group-count">{group.tasks.length}</span>
                  </h2>
                )}
                <ul className="task-list" aria-label={group.title ?? '待办任务'}>
                  {group.tasks.map((task) => (
                    <TaskRow
                      key={task.id}
                      task={task}
                      list={listsById[task.listId]}
                      showListName={showListName}
                      today={today}
                      now={now}
                      accent={color}
                      onToggle={onToggleTask}
                      onDelete={onDeleteTask}
                      onToggleImportant={onToggleImportant}
                      onToggleMyDay={onToggleMyDay}
                      onOpen={onOpenTask}
                    />
                  ))}
                </ul>
              </section>
            ) : null,
          )}

          {completedTasks.length > 0 && (
            <section className="completed-section" aria-label="已完成任务">
              <button
                type="button"
                className="completed-toggle"
                aria-expanded={completedOpen}
                onClick={() => setCompletedOpen((open) => !open)}
              >
                <ChevronIcon className={`chevron${completedOpen ? ' is-open' : ''}`} />
                <span>已完成</span>
                <span className="completed-count">{completedTasks.length}</span>
              </button>
              {completedOpen && (
                <ul className="task-list completed-list">
                  {completedTasks.map((task) => (
                    <TaskRow
                      key={task.id}
                      task={task}
                      list={listsById[task.listId]}
                      showListName={showListName}
                      today={today}
                      now={now}
                      accent={color}
                      onToggle={onToggleTask}
                      onDelete={onDeleteTask}
                      onToggleImportant={onToggleImportant}
                      onToggleMyDay={onToggleMyDay}
                      onOpen={onOpenTask}
                    />
                  ))}
                </ul>
              )}
            </section>
          )}

          {totalCount === 0 && <EmptyState title={emptyTitle} description={emptyDescription} />}
        </div>
      </div>
    </div>
  );
}

type TaskComposerProps = {
  accent: string;
  placeholder: string;
  onAdd: (title: string) => void;
};

function TaskComposer({ accent, placeholder, onAdd }: TaskComposerProps) {
  const [value, setValue] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);
  const canSubmit = value.trim().length > 0;

  const submit = () => {
    const title = value.trim();
    if (!title) return;
    onAdd(title);
    setValue('');
    inputRef.current?.focus();
  };

  return (
    <form
      className="task-composer"
      style={{ ['--list-color' as string]: accent }}
      onSubmit={(event) => {
        event.preventDefault();
        if (value.trim()) submit();
      }}
    >
      <button
        type="submit"
        className="composer-plus"
        aria-label="添加任务"
        tabIndex={-1}
        disabled={!canSubmit}
      >
        <PlusIcon />
      </button>
      <input
        ref={inputRef}
        type="text"
        value={value}
        maxLength={200}
        placeholder={placeholder}
        aria-label="任务标题"
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === 'Escape') {
            setValue('');
            event.currentTarget.blur();
          }
        }}
      />
      {canSubmit && (
        <button type="submit" className="composer-submit">
          添加
        </button>
      )}
    </form>
  );
}

type TaskRowProps = {
  task: TodoTask;
  list?: TodoList;
  showListName: boolean;
  today: string;
  now: number;
  accent: string;
  onToggle: (id: string) => void;
  onDelete: (task: TodoTask) => void;
  onToggleImportant: (id: string) => void;
  onToggleMyDay: (task: TodoTask) => void;
  onOpen: (task: TodoTask) => void;
};

function TaskRow({
  task,
  list,
  showListName,
  today,
  now,
  accent,
  onToggle,
  onDelete,
  onToggleImportant,
  onToggleMyDay,
  onOpen,
}: TaskRowProps) {
  const inMyDay = task.myDayDate === today;
  const isOverdue = !!task.dueDate && task.dueDate < today;
  const reminderOverdue =
    task.reminderAt !== null && task.reminderAt < now && !task.completed;
  const hasMeta =
    (showListName && !!list) ||
    !!task.dueDate ||
    task.reminderAt !== null ||
    !!task.recurrence;

  return (
    <li className={`task-row${task.completed ? ' is-completed' : ''}`}>
      <button
        type="button"
        role="checkbox"
        aria-checked={task.completed}
        aria-label={task.completed ? `取消完成：${task.title}` : `完成任务：${task.title}`}
        className="task-check"
        style={{ ['--list-color' as string]: accent }}
        onClick={() => onToggle(task.id)}
      >
        <CheckIcon />
      </button>

      <button
        type="button"
        className="task-body"
        aria-label={`打开任务详情：${task.title}`}
        onClick={() => onOpen(task)}
      >
        <span className="task-title">{task.title}</span>
        {hasMeta && (
          <span className="task-meta">
            {showListName && list && (
              <span className="task-list-tag">
                <span
                  className="task-list-dot"
                  style={{ background: list.color }}
                  aria-hidden="true"
                />
                {list.name}
              </span>
            )}
            {task.dueDate && (
              <span className={`task-due${isOverdue && !task.completed ? ' is-overdue' : ''}`}>
                <CalendarIcon />
                {formatDueLabel(task.dueDate, today)}
              </span>
            )}
            {task.reminderAt !== null && (
              <span
                className={`task-reminder${reminderOverdue ? ' is-overdue' : ''}`}
                title={`提醒：${formatFullDateTime(task.reminderAt)}`}
              >
                <BellIcon />
                {formatReminderLabel(task.reminderAt, today)}
                {reminderOverdue ? ' · 已逾期' : ''}
              </span>
            )}
            {task.recurrence && (
              <span className="task-repeat" title={`重复：${recurrenceLabel(task.recurrence)}`}>
                <RepeatIcon />
                {recurrenceLabel(task.recurrence)}
              </span>
            )}
          </span>
        )}
      </button>

      <div className="task-actions">
        <button
          type="button"
          className={`icon-button task-star${task.important ? ' is-on' : ''}`}
          aria-pressed={task.important}
          aria-label={task.important ? `取消重要：${task.title}` : `标记为重要：${task.title}`}
          title={task.important ? '取消重要' : '标记为重要'}
          onClick={() => onToggleImportant(task.id)}
        >
          <StarIcon filled={task.important} />
        </button>
        <button
          type="button"
          className={`icon-button task-sun${inMyDay ? ' is-on' : ''}`}
          aria-pressed={inMyDay}
          aria-label={
            inMyDay ? `从我的一天移除：${task.title}` : `加入我的一天：${task.title}`
          }
          title={inMyDay ? '从我的一天移除' : '加入我的一天'}
          onClick={() => onToggleMyDay(task)}
        >
          <SunIcon filled={inMyDay} />
        </button>
        <button
          type="button"
          className="icon-button danger task-delete"
          aria-label={`删除任务：${task.title}`}
          title="删除任务"
          onClick={() => onDelete(task)}
        >
          <TrashIcon />
        </button>
      </div>
    </li>
  );
}

function EmptyState({ title, description }: { title: string; description: string }) {
  return (
    <div className="empty-state">
      <div className="empty-illustration" aria-hidden="true">
        <svg viewBox="0 0 96 96" fill="none">
          <circle cx="48" cy="48" r="47" fill="#f3f6fb" />
          <rect x="27" y="29" width="42" height="42" rx="8" fill="#ffffff" stroke="#c8d6ea" strokeWidth="2" />
          <path d="M37 42h22M37 52h22M37 62h14" stroke="#c8d6ea" strokeWidth="2.4" strokeLinecap="round" />
          <circle cx="70" cy="66" r="15" fill="#2564cf" />
          <path d="M63 66l4.6 4.6L77 61.5" stroke="#ffffff" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </div>
      <h2>{title}</h2>
      <p>{description}</p>
    </div>
  );
}
