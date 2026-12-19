import { describe, expect, it } from 'vitest';
import { formatBytes } from '../format';
import { dict, translate } from '../i18n';

describe('i18n dictionary and formatters', () => {
  it('keeps RU and EN dictionaries in exact key parity', () => {
    const enKeys = Object.keys(dict.en).sort();
    const ruKeys = Object.keys(dict.ru).sort();
    expect(ruKeys).toEqual(enKeys);
    for (const k of enKeys as Array<keyof typeof dict.en>) {
      expect(translate('en', k).length).toBeGreaterThan(0);
      expect(translate('ru', k).length).toBeGreaterThan(0);
    }
  });

  it('formats byte counters deterministically', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(2048)).toBe('2.0 KiB');
    expect(formatBytes(1024 * 1024 * 5)).toBe('5.0 MiB');
  });
});
