import { api, setCsrfToken } from './api';
import type { HelpTopicId } from './help';
import { detectLang, translate, type I18nKey } from './i18n';
import { sseClient } from './sse';
import type { AdminAccount, Lang, RouteName, ThemeMode } from './types';

export interface ToastItem {
  id: number;
  kind: 'info' | 'ok' | 'err';
  text: string;
}

class AppState {
  ready = $state(false);
  needsSetup = $state(false);
  version = $state('');
  admin = $state<AdminAccount | null>(null);
  route = $state<RouteName>('dashboard');
  lang = $state<Lang>(detectLang());
  theme = $state<ThemeMode>(loadTheme());
  showHints = $state<boolean>(loadShowHints());
  helpOpen = $state(false);
  helpTopicId = $state<HelpTopicId | null>(null);
  sseConnected = $state(false);
  nodeCount = $state(0);
  inboxCount = $state(0);
  updateHasAction = $state(false);
  userFilterQuery = $state('');
  selectedNodeId = $state('');
  toasts = $state<ToastItem[]>([]);
  private nextToast = 1;
  private sseStatusUnsub: (() => void) | null = null;

  t(key: I18nKey): string {
    return translate(this.lang, key);
  }

  setLang(l: Lang): void {
    this.lang = l;
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('nezia_lang', l);
    }
    if (typeof document !== 'undefined') {
      document.documentElement.lang = l;
    }
  }

  setTheme(mode: ThemeMode): void {
    this.theme = mode;
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('nezia_theme', mode);
    }
    applyTheme(mode);
  }

  setShowHints(v: boolean): void {
    this.showHints = v;
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('nezia_hints', v ? '1' : '0');
    }
  }

  openHelp(topicId: HelpTopicId | null = null): void {
    this.helpTopicId = topicId;
    this.helpOpen = true;
  }

  closeHelp(): void {
    this.helpOpen = false;
  }

  openUser(query: string): void {
    this.userFilterQuery = query;
    this.route = 'users';
  }

  openNode(nodeId: string): void {
    this.selectedNodeId = nodeId;
    this.route = 'nodes';
  }

  toast(text: string, kind: 'info' | 'ok' | 'err' = 'ok'): void {
    const id = this.nextToast++;
    this.toasts = [...this.toasts, { id, kind, text }];
    setTimeout(() => {
      this.toasts = this.toasts.filter((t) => t.id !== id);
    }, 3600);
  }

  setAuthenticated(admin: AdminAccount, csrf: string): void {
    this.admin = admin;
    this.needsSetup = false;
    setCsrfToken(csrf);
    this.sseStatusUnsub?.();
    this.sseStatusUnsub = sseClient.onStatus((ok) => {
      this.sseConnected = ok;
    });
    sseClient.start();
    void api
      .systemUpdates()
      .then((res) => {
        this.updateHasAction = Boolean(res.has_action);
      })
      .catch(() => {
        // non-fatal background check
      });
  }

  async bootstrap(): Promise<void> {
    applyTheme(this.theme);
    try {
      const st = await api.setupStatus();
      this.needsSetup = st.needs_setup;
      this.version = st.version;
      if (!st.needs_setup) {
        try {
          const me = await api.me();
          this.setAuthenticated(me.admin, me.csrf_token);
        } catch {
          this.admin = null;
        }
      }
    } catch {
      this.admin = null;
    } finally {
      this.ready = true;
    }
  }

  async logout(): Promise<void> {
    try {
      await api.logout();
    } catch {
      // clear local session regardless
    }
    this.sseStatusUnsub?.();
    this.sseStatusUnsub = null;
    sseClient.stop();
    setCsrfToken('');
    this.admin = null;
  }
}

function loadTheme(): ThemeMode {
  if (typeof localStorage !== 'undefined') {
    const saved = localStorage.getItem('nezia_theme');
    if (saved === 'dark' || saved === 'light' || saved === 'auto') return saved;
  }
  return 'dark';
}

function loadShowHints(): boolean {
  if (typeof localStorage !== 'undefined') {
    const saved = localStorage.getItem('nezia_hints');
    if (saved === '0') return false;
  }
  return true;
}

export function applyTheme(mode: ThemeMode): void {
  if (typeof document === 'undefined') return;
  let resolved: 'dark' | 'light' = 'dark';
  if (mode === 'light') {
    resolved = 'light';
  } else if (mode === 'auto' && typeof window !== 'undefined' && window.matchMedia) {
    resolved = window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  }
  document.documentElement.setAttribute('data-theme', resolved);
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', resolved === 'light' ? '#FFFFFF' : '#111114');
  }
}

export const app = new AppState();
