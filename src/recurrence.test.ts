import { describe, expect, it } from 'vitest';
import {
  nextOccurrenceDate,
  normalizeRecurrence,
  recurrenceLabel,
} from './recurrence';

describe('nextOccurrenceDate', () => {
  it('advances daily and weekly rules', () => {
    expect(nextOccurrenceDate('2026-12-14', { kind: 'daily' })).toBe('2026-12-15');
    expect(nextOccurrenceDate('2026-12-14', { kind: 'weekly' })).toBe('2026-12-21');
  });

  it('skips weekends for weekdays rules', () => {
    expect(nextOccurrenceDate('2026-12-18', { kind: 'weekdays' })).toBe('2026-12-21');
    expect(nextOccurrenceDate('2026-12-19', { kind: 'weekdays' })).toBe('2026-12-21');
    expect(nextOccurrenceDate('2026-12-20', { kind: 'weekdays' })).toBe('2026-12-21');
  });

  it('clamps month-end and leap-year dates', () => {
    expect(nextOccurrenceDate('2026-01-31', { kind: 'monthly' })).toBe('2026-02-28');
    expect(nextOccurrenceDate('2024-02-29', { kind: 'yearly' })).toBe('2025-02-28');
  });

  it('supports custom day/week/month/year intervals', () => {
    expect(
      nextOccurrenceDate('2026-12-14', { kind: 'custom', interval: 2, unit: 'week' }),
    ).toBe('2026-12-28');
    expect(
      nextOccurrenceDate('2026-01-31', { kind: 'custom', interval: 3, unit: 'month' }),
    ).toBe('2026-04-30');
    expect(
      nextOccurrenceDate('2026-12-14', { kind: 'custom', interval: 10, unit: 'day' }),
    ).toBe('2026-12-24');
  });

  it('formats labels and normalizes persisted rules', () => {
    expect(recurrenceLabel({ kind: 'weekdays' })).toBe('每个工作日');
    expect(recurrenceLabel({ kind: 'custom', interval: 2, unit: 'week' })).toBe(
      '每 2 周',
    );
    expect(normalizeRecurrence({ kind: 'custom', interval: 0, unit: 'day' })).toEqual({
      kind: 'custom',
      interval: 1,
      unit: 'day',
    });
    expect(normalizeRecurrence({ kind: 'bogus' })).toBeNull();
  });
});
