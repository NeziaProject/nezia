import type { Lang } from './types';

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  return idx === 0 ? `${Math.round(val)} B` : `${val.toFixed(1)} ${units[idx]}`;
}

export function formatRelativeTime(iso: string | undefined, lang: Lang): string {
  if (!iso) return lang === 'ru' ? 'никогда' : 'never';
  const diffSec = Math.floor((Date.now() - new Date(iso).getTime()) / 1000);
  if (!Number.isFinite(diffSec)) return iso;
  if (diffSec < 60) return lang === 'ru' ? 'только что' : 'just now';
  if (diffSec < 3600) {
    const m = Math.floor(diffSec / 60);
    return lang === 'ru' ? `${m} мин назад` : `${m}m ago`;
  }
  if (diffSec < 86400) {
    const h = Math.floor(diffSec / 3600);
    return lang === 'ru' ? `${h} ч назад` : `${h}h ago`;
  }
  const d = Math.floor(diffSec / 86400);
  return lang === 'ru' ? `${d} дн назад` : `${d}d ago`;
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

export function shortId(id: string): string {
  return id.length > 8 ? id.slice(0, 8) : id;
}

const MONTHS_EN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const MONTHS_RU = ['янв', 'фев', 'мар', 'апр', 'май', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек'];

export function formatMonthLabel(ym: string | undefined, lang: Lang): string {
  const src = ym && /^\d{4}-\d{2}$/.test(ym) ? ym : new Date().toISOString().slice(0, 7);
  const year = src.slice(0, 4);
  const m = Number(src.slice(5, 7));
  if (!Number.isFinite(m) || m < 1 || m > 12) return src;
  const name = lang === 'ru' ? MONTHS_RU[m - 1] : MONTHS_EN[m - 1];
  return `${name} ${year}`;
}

export function summarizeUserAgent(ua: string | undefined): string {
  if (!ua) return '—';
  let browser = 'Browser';
  if (/Edg\//i.test(ua)) browser = 'Edge';
  else if (/OPR\/|Opera/i.test(ua)) browser = 'Opera';
  else if (/Firefox\//i.test(ua)) browser = 'Firefox';
  else if (/Chrome\//i.test(ua) && !/Chromium/i.test(ua)) browser = 'Chrome';
  else if (/Safari\//i.test(ua)) browser = 'Safari';
  else if (/curl\//i.test(ua)) browser = 'curl';

  let os = '';
  if (/iPhone|iPad|iPod/i.test(ua)) os = 'iOS';
  else if (/Android/i.test(ua)) os = 'Android';
  else if (/Mac OS X|Macintosh/i.test(ua)) os = 'macOS';
  else if (/Windows/i.test(ua)) os = 'Windows';
  else if (/Linux/i.test(ua)) os = 'Linux';
  return os ? `${browser} · ${os}` : browser;
}
