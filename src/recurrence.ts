import { addDays, parseDateKey, toDateKey } from './date';

export type RecurrenceUnit = 'day' | 'week' | 'month' | 'year';

export type Recurrence =
  | { kind: 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'yearly'; anchorDay?: number }
  | { kind: 'custom'; interval: number; unit: RecurrenceUnit; anchorDay?: number };

export const RECURRENCE_OPTIONS = [
  { value: 'none', label: '不重复' },
  { value: 'daily', label: '每天' },
  { value: 'weekdays', label: '每个工作日' },
  { value: 'weekly', label: '每周' },
  { value: 'monthly', label: '每月' },
  { value: 'yearly', label: '每年' },
  { value: 'custom', label: '自定义间隔' },
] as const;

export const RECURRENCE_UNITS: { value: RecurrenceUnit; label: string }[] = [
  { value: 'day', label: '天' },
  { value: 'week', label: '周' },
  { value: 'month', label: '月' },
  { value: 'year', label: '年' },
];

const UNIT_LABELS: Record<RecurrenceUnit, string> = {
  day: '天',
  week: '周',
  month: '月',
  year: '年',
};

function normalizeAnchorDay(value: unknown): number | undefined {
  if (typeof value !== 'number' || !Number.isFinite(value)) return undefined;
  const day = Math.floor(value);
  if (day < 1 || day > 31) return undefined;
  return day;
}

/** 只有按月/按年推进的规则才需要锚点日。 */
function usesMonthAnchor(rule: Recurrence): boolean {
  if (rule.kind === 'monthly' || rule.kind === 'yearly') return true;
  return rule.kind === 'custom' && (rule.unit === 'month' || rule.unit === 'year');
}

export function normalizeRecurrence(value: unknown): Recurrence | null {
  if (!value || typeof value !== 'object') return null;
  const kind = (value as { kind?: unknown }).kind;
  const anchorDay = normalizeAnchorDay((value as { anchorDay?: unknown }).anchorDay);
  if (
    kind === 'daily' ||
    kind === 'weekdays' ||
    kind === 'weekly' ||
    kind === 'monthly' ||
    kind === 'yearly'
  ) {
    return anchorDay === undefined ? { kind } : { kind, anchorDay };
  }
  if (kind === 'custom') {
    const raw = value as { interval?: unknown; unit?: unknown };
    const interval = Number(raw.interval);
    const unit = raw.unit;
    const validUnit = unit === 'day' || unit === 'week' || unit === 'month' || unit === 'year';
    if (!validUnit || !Number.isFinite(interval)) return null;
    const rule: Recurrence = {
      kind: 'custom',
      interval: Math.min(999, Math.max(1, Math.floor(interval))),
      unit,
    };
    return anchorDay === undefined ? rule : { ...rule, anchorDay };
  }
  return null;
}

/**
 * 把当前截止日的"日"记为锚点日。
 * 没有锚点时，1 月 31 日的每月任务会依次变成 2/28、3/28……永久漂移；
 * 有了锚点，下一次总是按 31 号（月末自动钳制）推进。
 */
export function anchorRecurrence(rule: Recurrence | null, dueDate: string): Recurrence | null {
  if (!rule || !usesMonthAnchor(rule) || rule.anchorDay !== undefined) return rule;
  const date = parseDateKey(dueDate);
  if (!date) return rule;
  return { ...rule, anchorDay: date.getDate() };
}

export function recurrenceLabel(rule: Recurrence): string {
  if (rule.kind === 'custom') {
    return `每 ${rule.interval} ${UNIT_LABELS[rule.unit]}`;
  }
  switch (rule.kind) {
    case 'daily':
      return '每天';
    case 'weekdays':
      return '每个工作日';
    case 'weekly':
      return '每周';
    case 'monthly':
      return '每月';
    case 'yearly':
      return '每年';
  }
}

function addMonthsClamped(key: string, months: number, anchorDay?: number): string {
  const date = parseDateKey(key);
  if (!date) return key;
  const targetIndex = date.getMonth() + months;
  const targetYear = date.getFullYear() + Math.floor(targetIndex / 12);
  const targetMonth = ((targetIndex % 12) + 12) % 12;
  const lastDay = new Date(targetYear, targetMonth + 1, 0).getDate();
  const day = Math.min(anchorDay ?? date.getDate(), lastDay);
  return toDateKey(new Date(targetYear, targetMonth, day));
}

export function nextOccurrenceDate(dueDate: string, rule: Recurrence): string {
  switch (rule.kind) {
    case 'daily':
      return addDays(dueDate, 1);
    case 'weekdays': {
      let next = addDays(dueDate, 1);
      for (let i = 0; i < 7; i += 1) {
        const date = parseDateKey(next);
        if (!date) return next;
        const day = date.getDay();
        if (day !== 0 && day !== 6) return next;
        next = addDays(next, 1);
      }
      return next;
    }
    case 'weekly':
      return addDays(dueDate, 7);
    case 'monthly':
      return addMonthsClamped(dueDate, 1, rule.anchorDay);
    case 'yearly':
      return addMonthsClamped(dueDate, 12, rule.anchorDay);
    case 'custom': {
      const interval = Math.min(999, Math.max(1, Math.floor(rule.interval)));
      switch (rule.unit) {
        case 'day':
          return addDays(dueDate, interval);
        case 'week':
          return addDays(dueDate, interval * 7);
        case 'month':
          return addMonthsClamped(dueDate, interval, rule.anchorDay);
        case 'year':
          return addMonthsClamped(dueDate, interval * 12, rule.anchorDay);
      }
    }
  }
}
