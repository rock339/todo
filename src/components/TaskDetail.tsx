import { useEffect, useRef } from 'react';
import {
  addDays,
  combineDateTime,
  formatFullDate,
  formatFullDateTime,
  toDateTimeParts,
} from '../date';
import {
  RECURRENCE_OPTIONS,
  RECURRENCE_UNITS,
  recurrenceLabel,
  type Recurrence,
  type RecurrenceUnit,
} from '../recurrence';
import type { TodoList, TodoTask } from '../store';
import {
  BellIcon,
  CalendarIcon,
  CloseIcon,
  RepeatIcon,
  StarIcon,
  SunIcon,
  TrashIcon,
} from './Icons';

type TaskDetailProps = {
  task: TodoTask;
  list: TodoList;
  today: string;
  now: number;
  notificationPermission: NotificationPermission | 'unsupported';
  onClose: () => void;
  onToggleImportant: () => void;
  onToggleMyDay: () => void;
  onSetDueDate: (dueDate: string | null) => void;
  onSetReminder: (reminderAt: number | null) => void;
  onSetRecurrence: (recurrence: Recurrence | null) => void;
  onDelete: () => void;
};

export function TaskDetail({
  task,
  list,
  today,
  now,
  notificationPermission,
  onClose,
  onToggleImportant,
  onToggleMyDay,
  onSetDueDate,
  onSetReminder,
  onSetRecurrence,
  onDelete,
}: TaskDetailProps) {
  const closeRef = useRef<HTMLButtonElement>(null);
  const onCloseRef = useRef(onClose);
  const inMyDay = task.myDayDate === today;
  const isOverdue = !!task.dueDate && task.dueDate < today;
  const reminderParts =
    task.reminderAt !== null ? toDateTimeParts(task.reminderAt) : null;
  const reminderOverdue =
    task.reminderAt !== null && task.reminderAt < now && !task.completed;
  const customRule = task.recurrence?.kind === 'custom' ? task.recurrence : null;
  const tomorrow = addDays(today, 1);
  const nextWeek = addDays(today, 7);

  const permissionText =
    notificationPermission === 'granted'
      ? '浏览器通知已开启，页面打开时会按时提醒。'
      : notificationPermission === 'denied'
        ? '浏览器通知未授权，到点将在页面内提醒。'
        : notificationPermission === 'unsupported'
          ? '当前浏览器不支持系统通知，到点将在页面内提醒。'
          : '首次设置提醒时会请求浏览器通知权限。';

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    closeRef.current?.focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onCloseRef.current();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const handleReminderDate = (value: string) => {
    if (!value) {
      onSetReminder(null);
      return;
    }
    onSetReminder(combineDateTime(value, reminderParts?.time ?? '09:00'));
  };

  const handleReminderTime = (value: string) => {
    if (!value) {
      onSetReminder(null);
      return;
    }
    onSetReminder(combineDateTime(reminderParts?.date ?? today, value));
  };

  const handleRuleChange = (value: string) => {
    if (value === 'none') {
      onSetRecurrence(null);
      return;
    }
    if (value === 'custom') {
      onSetRecurrence(customRule ?? { kind: 'custom', interval: 1, unit: 'day' });
      return;
    }
    if (
      value === 'daily' ||
      value === 'weekdays' ||
      value === 'weekly' ||
      value === 'monthly' ||
      value === 'yearly'
    ) {
      onSetRecurrence({ kind: value });
    }
  };

  return (
    <>
      <div
        className="detail-backdrop"
        onMouseDown={(event) => {
          if (event.target === event.currentTarget) onClose();
        }}
      />
      <aside
        className="detail-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="detail-title"
      >
        <header className="detail-header">
          <span className="detail-eyebrow">任务详情</span>
          <button
            type="button"
            className="icon-button"
            ref={closeRef}
            onClick={onClose}
            aria-label="关闭任务详情"
          >
            <CloseIcon />
          </button>
        </header>

        <div className="detail-body">
          <div className="detail-status-row">
            <span className="detail-list-chip">
              <span
                className="task-list-dot"
                style={{ background: list.color }}
                aria-hidden="true"
              />
              {list.name}
            </span>
            {task.completed && <span className="detail-done-chip">已完成</span>}
          </div>

          <h2 id="detail-title" className="detail-title">
            {task.title}
          </h2>

          <div className="detail-actions">
            <button
              type="button"
              className={`detail-toggle detail-toggle-important${
                task.important ? ' is-on' : ''
              }`}
              aria-pressed={task.important}
              onClick={onToggleImportant}
            >
              <span className="detail-toggle-icon is-star" aria-hidden="true">
                <StarIcon filled={task.important} />
              </span>
              <span className="detail-toggle-label">
                {task.important ? '已标记为重要' : '标记为重要'}
              </span>
              <span
                className={`detail-switch${task.important ? ' is-on' : ''}`}
                aria-hidden="true"
              >
                <span />
              </span>
            </button>

            <button
              type="button"
              className={`detail-toggle detail-toggle-myday${inMyDay ? ' is-on' : ''}`}
              aria-pressed={inMyDay}
              onClick={onToggleMyDay}
            >
              <span className="detail-toggle-icon is-sun" aria-hidden="true">
                <SunIcon filled={inMyDay} />
              </span>
              <span className="detail-toggle-label">
                {inMyDay ? '已在我的一天' : '添加到我的一天'}
              </span>
              <span
                className={`detail-switch${inMyDay ? ' is-on' : ''}`}
                aria-hidden="true"
              >
                <span />
              </span>
            </button>
          </div>

          <section className="detail-section">
            <div className="detail-section-head">
              <CalendarIcon />
              <span>截止日期</span>
            </div>
            <p className={`detail-due-text${task.dueDate ? '' : ' is-empty'}`}>
              {task.dueDate
                ? `${formatFullDate(task.dueDate)}${
                    isOverdue && !task.completed ? ' · 已逾期' : ''
                  }`
                : '未设置截止日期'}
            </p>
            <div className="due-quick">
              <button
                type="button"
                className={task.dueDate === today ? 'is-active' : ''}
                onClick={() => onSetDueDate(today)}
              >
                今天
              </button>
              <button
                type="button"
                className={task.dueDate === tomorrow ? 'is-active' : ''}
                onClick={() => onSetDueDate(tomorrow)}
              >
                明天
              </button>
              <button
                type="button"
                className={task.dueDate === nextWeek ? 'is-active' : ''}
                onClick={() => onSetDueDate(nextWeek)}
              >
                下周
              </button>
              {task.dueDate && (
                <button type="button" className="due-clear" onClick={() => onSetDueDate(null)}>
                  清除
                </button>
              )}
            </div>
            <input
              type="date"
              className="date-input"
              aria-label="选择截止日期"
              value={task.dueDate ?? ''}
              onChange={(event) => onSetDueDate(event.target.value || null)}
            />
          </section>

          <section className="detail-section">
            <div className="detail-section-head">
              <BellIcon />
              <span>提醒</span>
              {reminderOverdue && <span className="detail-overdue-tag">已逾期</span>}
            </div>
            <p className={`detail-due-text${task.reminderAt ? '' : ' is-empty'}`}>
              {task.reminderAt !== null
                ? formatFullDateTime(task.reminderAt)
                : '未设置提醒'}
            </p>
            <div className="reminder-inputs">
              <input
                type="date"
                className="date-input"
                aria-label="提醒日期"
                value={reminderParts?.date ?? ''}
                onChange={(event) => handleReminderDate(event.target.value)}
              />
              <input
                type="time"
                className="date-input"
                aria-label="提醒时间"
                value={reminderParts?.time ?? ''}
                onChange={(event) => handleReminderTime(event.target.value)}
              />
            </div>
            <div className="reminder-footer">
              {task.reminderAt !== null && (
                <button
                  type="button"
                  className="detail-text-button"
                  onClick={() => onSetReminder(null)}
                >
                  清除提醒
                </button>
              )}
              <span
                className={`detail-permission${
                  notificationPermission === 'denied' ||
                  notificationPermission === 'unsupported'
                    ? ' is-warning'
                    : ''
                }`}
              >
                {permissionText}
              </span>
            </div>
          </section>

          <section className="detail-section">
            <div className="detail-section-head">
              <RepeatIcon />
              <span>重复</span>
              {task.recurrence && (
                <span className="detail-repeat-chip">{recurrenceLabel(task.recurrence)}</span>
              )}
            </div>
            <select
              className="repeat-select"
              aria-label="重复规则"
              value={task.recurrence?.kind ?? 'none'}
              onChange={(event) => handleRuleChange(event.target.value)}
            >
              {RECURRENCE_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
            {customRule && (
              <div className="repeat-custom">
                <span>每</span>
                <input
                  type="number"
                  className="repeat-number"
                  aria-label="自定义重复间隔"
                  min={1}
                  max={999}
                  value={customRule.interval}
                  onChange={(event) => {
                    const value = Math.min(
                      999,
                      Math.max(1, Math.floor(Number(event.target.value) || 1)),
                    );
                    onSetRecurrence({ ...customRule, interval: value });
                  }}
                />
                <select
                  className="repeat-unit"
                  aria-label="重复间隔单位"
                  value={customRule.unit}
                  onChange={(event) =>
                    onSetRecurrence({
                      ...customRule,
                      unit: event.target.value as RecurrenceUnit,
                    })
                  }
                >
                  {RECURRENCE_UNITS.map((unit) => (
                    <option key={unit.value} value={unit.value}>
                      {unit.label}
                    </option>
                  ))}
                </select>
                <span>重复</span>
              </div>
            )}
            <p className="detail-hint">
              {task.recurrence
                ? '完成当前任务后，截止日期会自动推进到下一次，本次完成记录保留在已完成区。'
                : '设置重复后，完成任务不会消失，截止日期会按规则推进。'}
            </p>
          </section>
        </div>

        <footer className="detail-footer">
          <button type="button" className="detail-delete" onClick={onDelete}>
            <TrashIcon />
            删除任务
          </button>
        </footer>
      </aside>
    </>
  );
}
