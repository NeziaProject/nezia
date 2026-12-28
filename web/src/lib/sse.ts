import type { SSEEvent } from './types';

type Listener = (ev: SSEEvent) => void;
type StatusListener = (connected: boolean) => void;

const SSE_EVENTS = [
  'node.report',
  'node.registered',
  'node.online',
  'node.offline',
  'node.adopted',
  'node.reconcile_error',
  'node.reconcile_recovered',
  'node.audit_warn',
  'peer.created',
  'peer.reissued',
  'peer.transferred',
  'invite.redeemed',
  'request.created',
  'request.updated',
  'ticket.created',
  'ticket.replied',
  'cp.upgraded',
  'agent.upgraded',
  'agent.upgrade_failed',
  'uplink.failover',
  'uplink.recovered',
  'update.available',
  'backup.s3_failed',
];

export class SSEClient {
  private source: EventSource | null = null;
  private listeners = new Set<Listener>();
  private statusListeners = new Set<StatusListener>();
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private backoffMs = 1500;
  private active = false;

  start(): void {
    if (this.active || typeof EventSource === 'undefined') return;
    this.active = true;
    this.connect();
  }

  stop(): void {
    this.active = false;
    if (this.retryTimer) {
      clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
    this.source?.close();
    this.source = null;
    this.notifyStatus(false);
  }

  subscribe(fn: Listener): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  onStatus(fn: StatusListener): () => void {
    this.statusListeners.add(fn);
    return () => this.statusListeners.delete(fn);
  }

  private connect(): void {
    if (!this.active) return;
    const es = new EventSource('/api/v1/events/stream', { withCredentials: true });
    this.source = es;

    es.onopen = () => {
      this.backoffMs = 1500;
      this.notifyStatus(true);
    };

    es.onerror = () => {
      es.close();
      this.source = null;
      this.notifyStatus(false);
      if (!this.active) return;
      this.retryTimer = setTimeout(() => this.connect(), this.backoffMs);
      this.backoffMs = Math.min(this.backoffMs * 2, 20000);
    };

    const dispatch = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as SSEEvent;
        for (const fn of this.listeners) fn(parsed);
      } catch {
        // ignore malformed frames
      }
    };

    for (const evType of SSE_EVENTS) {
      es.addEventListener(evType, dispatch as EventListener);
    }
  }

  private notifyStatus(connected: boolean): void {
    for (const fn of this.statusListeners) fn(connected);
  }
}

export const sseClient = new SSEClient();
