import { describe, expect, it } from 'vitest';
import { formatBytes, formatRelativeTime } from './format';

describe('formatBytes', () => {
  it('uses binary units with one decimal', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(3 * 1024 * 1024 * 1024)).toBe('3 GB');
  });
});

describe('formatRelativeTime', () => {
  const now = new Date('2026-12-04T12:00:00Z');
  it('counts minutes, hours and days since the timestamp', () => {
    expect(formatRelativeTime('2026-12-04T11:59:30Z', now)).toBe('just now');
    expect(formatRelativeTime('2026-12-04T11:55:00Z', now)).toBe('5m ago');
    expect(formatRelativeTime('2026-12-04T09:00:00Z', now)).toBe('3h ago');
    expect(formatRelativeTime('2026-12-02T12:00:00Z', now)).toBe('2d ago');
  });
});
