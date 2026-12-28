import { describe, expect, it } from 'vitest';
import {
  getHelpTopic,
  getRouteHelpTopics,
  HELP_CATEGORIES,
  HELP_TOPICS,
  searchHelpTopics,
} from '../help';

describe('WebUI help knowledge base', () => {
  it('has complete RU/EN copy and unique IDs for every topic', () => {
    const seen = new Set<string>();
    const validCats = new Set(HELP_CATEGORIES.map((c) => c.id));
    for (const topic of HELP_TOPICS) {
      expect(seen.has(topic.id)).toBe(false);
      seen.add(topic.id);
      expect(validCats.has(topic.category)).toBe(true);
      expect(topic.routes.length).toBeGreaterThan(0);
      expect(topic.title.ru.trim().length).toBeGreaterThan(2);
      expect(topic.title.en.trim().length).toBeGreaterThan(2);
      expect(topic.summary.ru.trim().length).toBeGreaterThan(10);
      expect(topic.summary.en.trim().length).toBeGreaterThan(10);
      expect(topic.details.ru.trim().length).toBeGreaterThan(20);
      expect(topic.details.en.trim().length).toBeGreaterThan(20);
      if (topic.tip) {
        expect(topic.tip.ru.trim().length).toBeGreaterThan(5);
        expect(topic.tip.en.trim().length).toBeGreaterThan(5);
      }
      expect(getHelpTopic(topic.id).id).toBe(topic.id);
    }
  });

  it('finds topics by RU, EN, and technical keywords', () => {
    expect(searchHelpTopics('stealth', 'ru').some((t) => t.id === 'stealth_acl')).toBe(true);
    expect(searchHelpTopics('8443', 'en').some((t) => t.id === 'fleet_mtls')).toBe(true);
    expect(searchHelpTopics('blackhole', 'ru').some((t) => t.id === 'uplinks_killswitch')).toBe(true);
    expect(searchHelpTopics('routed_cidrs', 'en', 'routing').some((t) => t.id === 'routed_cidrs')).toBe(true);
  });

  it('returns contextual topics for every main route', () => {
    expect(getRouteHelpTopics('dashboard').length).toBeGreaterThan(0);
    expect(getRouteHelpTopics('nodes').length).toBeGreaterThan(0);
    expect(getRouteHelpTopics('users').length).toBeGreaterThan(0);
    expect(getRouteHelpTopics('settings').length).toBeGreaterThan(0);
  });
});
