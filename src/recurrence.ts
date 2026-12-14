import { addDays, parseDateKey, toDateKey } from './date';

export type RecurrenceUnit = 'day' | 'week' | 'month' | 'year';

export type Recurrence =
  | { kind: 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'yearly' }
  | { kind: 'custom'; interval: number; unit: RecurrenceUnit };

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

export function normalizeRecurrence(value: unknown): Recurrence | null {
  if (!value || typeof value !== 'object') return null;
  const kind = (value as { kind?: unknown }).kind;
  if (
    kind === 'daily' ||
    kind === 'weekdays' ||
    kind === 'weekly' ||
    kind === 'monthly' ||
    kind === 'yearly'
  ) {
    return { kind };
  }
  if (kind === 'custom') {
    const raw = value as { interval?: unknown; unit?: unknown };
    const interval = Number(raw.interval);
    const unit = raw.unit;
    const validUnit = unit === 'day' || unit === 'week' || unit === 'month' || unit === 'year';
    if (!validUnit || !Number.isFinite(interval)) return null;
    return {
      kind: 'custom',
      interval: Math.min(999, Math.max(1, Math.floor(interval))),
      unit,
    };
  }
  return null;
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

function addMonthsClamped(key: string, months: number): string {
  const date = parseDateKey(key);
  if (!date) return key;
  const targetIndex = date.getMonth() + months;
  const targetYear = date.getFullYear() + Math.floor(targetIndex / 12);
  const targetMonth = ((targetIndex % 12) + 12) % 12;
  const lastDay = new Date(targetYear, targetMonth + 1, 0).getDate();
  return toDateKey(
    new Date(targetYear, targetMonth, Math.min(date.getDate(), lastDay)),
  );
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
      return addMonthsClamped(dueDate, 1);
    case 'yearly':
      return addMonthsClamped(dueDate, 12);
    case 'custom': {
      const interval = Math.min(999, Math.max(1, Math.floor(rule.interval)));
      switch (rule.unit) {
        case 'day':
          return addDays(dueDate, interval);
        case 'week':
          return addDays(dueDate, interval * 7);
        case 'month':
          return addMonthsClamped(dueDate, interval);
        case 'year':
          return addMonthsClamped(dueDate, interval * 12);
      }
    }
  }
}
