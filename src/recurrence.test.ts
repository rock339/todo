import { describe, expect, it } from 'vitest';
import {
  anchorRecurrence,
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

  it('keeps month-end anchor instead of drifting (31st stays the 31st)', () => {
    const rule = anchorRecurrence({ kind: 'monthly' }, '2026-01-31');
    expect(rule).toEqual({ kind: 'monthly', anchorDay: 31 });
    // 1/31 -> 2/28（钳制）-> 3/31（回到锚点），而不是每次都从 28 号往后推。
    const feb = nextOccurrenceDate('2026-01-31', rule!);
    expect(feb).toBe('2026-02-28');
    const mar = nextOccurrenceDate(feb, rule!);
    expect(mar).toBe('2026-03-31');
    const apr = nextOccurrenceDate(mar, rule!);
    expect(apr).toBe('2026-04-30');
    expect(nextOccurrenceDate(apr, rule!)).toBe('2026-05-31');
  });

  it('applies the same anchor to yearly and custom month rules', () => {
    const leap = anchorRecurrence({ kind: 'yearly' }, '2024-02-29');
    expect(leap).toEqual({ kind: 'yearly', anchorDay: 29 });
    expect(nextOccurrenceDate('2024-02-29', leap!)).toBe('2025-02-28');
    expect(nextOccurrenceDate('2025-02-28', leap!)).toBe('2026-02-28');

    const custom = anchorRecurrence(
      { kind: 'custom', interval: 3, unit: 'month' },
      '2026-01-31',
    );
    expect(nextOccurrenceDate('2026-01-31', custom!)).toBe('2026-04-30');
    expect(nextOccurrenceDate('2026-04-30', custom!)).toBe('2026-07-31');
  });

  it('preserves anchorDay through normalization and ignores invalid values', () => {
    expect(normalizeRecurrence({ kind: 'monthly', anchorDay: 31 })).toEqual({
      kind: 'monthly',
      anchorDay: 31,
    });
    expect(normalizeRecurrence({ kind: 'monthly', anchorDay: 0 })).toEqual({
      kind: 'monthly',
    });
    expect(normalizeRecurrence({ kind: 'monthly', anchorDay: 99 })).toEqual({
      kind: 'monthly',
    });
    // 已有锚点时不再覆盖。
    expect(anchorRecurrence({ kind: 'monthly', anchorDay: 15 }, '2026-01-31')).toEqual({
      kind: 'monthly',
      anchorDay: 15,
    });
    // 按天/按周的规则不需要锚点。
    expect(anchorRecurrence({ kind: 'daily' }, '2026-01-31')).toEqual({ kind: 'daily' });
  });
});
