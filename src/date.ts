const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];

export function toDateKey(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

export function todayKey(): string {
  return toDateKey(new Date());
}

export function isDateKey(value: unknown): value is string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const parsed = parseDateKey(value);
  return parsed !== null;
}

export function parseDateKey(key: string): Date | null {
  const parts = key.split('-').map(Number);
  if (parts.length !== 3 || parts.some((part) => !Number.isInteger(part))) return null;
  const [year, month, day] = parts;
  const date = new Date(year, month - 1, day);
  if (
    date.getFullYear() !== year ||
    date.getMonth() !== month - 1 ||
    date.getDate() !== day
  ) {
    return null;
  }
  return date;
}

export function addDays(key: string, days: number): string {
  const date = parseDateKey(key) ?? new Date();
  return toDateKey(new Date(date.getFullYear(), date.getMonth(), date.getDate() + days));
}

export function formatDueLabel(key: string, today: string): string {
  if (key === today) return '今天';
  if (key === addDays(today, 1)) return '明天';
  if (key === addDays(today, -1)) return '昨天';

  const date = parseDateKey(key);
  if (!date) return key;
  const todayDate = parseDateKey(today);
  const sameYear = todayDate ? date.getFullYear() === todayDate.getFullYear() : true;
  const month = date.getMonth() + 1;
  const day = date.getDate();
  return sameYear ? `${month}月${day}日` : `${date.getFullYear()}年${month}月${day}日`;
}

export function formatLongDate(key: string): string {
  const date = parseDateKey(key);
  if (!date) return key;
  return `${date.getMonth() + 1}月${date.getDate()}日 · 星期${WEEKDAYS[date.getDay()]}`;
}

export function formatFullDate(key: string): string {
  const date = parseDateKey(key);
  if (!date) return key;
  return `${date.getFullYear()}年${date.getMonth() + 1}月${date.getDate()}日 星期${WEEKDAYS[date.getDay()]}`;
}

export function toTimeKey(date: Date): string {
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  return `${hours}:${minutes}`;
}

export function combineDateTime(dateKey: string, timeKey: string): number | null {
  const date = parseDateKey(dateKey);
  const match = /^(\d{2}):(\d{2})$/.exec(timeKey);
  if (!date || !match) return null;
  const hours = Number(match[1]);
  const minutes = Number(match[2]);
  if (hours > 23 || minutes > 59) return null;
  return new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate(),
    hours,
    minutes,
    0,
    0,
  ).getTime();
}

export function toDateTimeParts(timestamp: number): { date: string; time: string } {
  const date = new Date(timestamp);
  return { date: toDateKey(date), time: toTimeKey(date) };
}

export function formatReminderLabel(timestamp: number, today: string): string {
  const { date, time } = toDateTimeParts(timestamp);
  return `${formatDueLabel(date, today)} ${time}`;
}

export function formatFullDateTime(timestamp: number): string {
  const { date, time } = toDateTimeParts(timestamp);
  return `${formatFullDate(date)} ${time}`;
}
