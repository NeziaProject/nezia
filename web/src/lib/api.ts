import type {
  AdminAccount,
  AuditLog,
  AWG31UpgradePlan,
  BackupFileInfo,
  BackupManifest,
  BlueprintApplyResult,
  BlueprintPlanResult,
  BlueprintPreset,
  BotStatus,
  ClientAppsResponse,
  DomainCheckResult,
  DomainSettings,
  FleetDoctorReport,
  FleetEvent,
  FleetLinkResult,
  Invite,
  InviteRedemption,
  InvitesResponse,
  MeshPolicy,
  MeshRoutedHint,
  MigrateLegacySummary,
  MigrateSummary,
  MTLSSettings,
  NodeInterface,
  NodeItem,
  Peer,
  PeerDetailResponse,
  PeerShareInfo,
  RelayForward,
  S3BackupSettings,
  S3BackupUploadResult,
  SmartEntryPolicy,
  SmartEntryStatus,
  SSHProbeResult,
  SystemUpdatesResponse,
  Ticket,
  TicketMessage,
  TrafficSnapshot,
  ULMCatalogItem,
  ULMPreviewResult,
  UplinksPolicy,
  UplinksReport,
  UplinkSpec,
  User,
  VPNRequest,
  WebSession,
} from './types';

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

let csrfToken = '';

export function setCsrfToken(token: string): void {
  csrfToken = token;
}

export function getCsrfToken(): string {
  return csrfToken;
}

export async function request<T>(
  path: string,
  opts: { method?: string; body?: unknown; fetchImpl?: typeof fetch } = {}
): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken;
  }
  const fn = opts.fetchImpl ?? fetch;
  const res = await fn(path, {
    method,
    credentials: 'same-origin',
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  });

  if (!res.ok) {
    let msg = res.statusText || `HTTP ${res.status}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) msg = data.error;
    } catch {
      // keep default status text
    }
    throw new ApiError(res.status, msg);
  }
  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export const api = {
  setupStatus: () => request<{ needs_setup: boolean; version: string }>('/api/v1/setup/status'),
  setupComplete: (token: string, username: string, password: string) =>
    request<{ admin: AdminAccount; csrf_token: string }>('/api/v1/setup/complete', {
      method: 'POST',
      body: { token, username, password },
    }),

  login: (username: string, password: string, totp_code?: string) =>
    request<{ admin: AdminAccount; csrf_token: string }>('/api/v1/auth/login', {
      method: 'POST',
      body: { username, password, totp_code: totp_code || '' },
    }),
  botOtpStart: (username: string) =>
    request<{ challenge_id: string; code: string; expires_at: string; bot_username?: string }>(
      '/api/v1/auth/bot-otp/start',
      { method: 'POST', body: { username } }
    ),
  botOtpStatus: (id: string) =>
    request<{ status: string; expires_at: string }>(`/api/v1/auth/bot-otp/${encodeURIComponent(id)}`),
  botOtpExchange: (challenge_id: string, code: string) =>
    request<{ admin: AdminAccount; csrf_token: string }>('/api/v1/auth/bot-otp/exchange', {
      method: 'POST',
      body: { challenge_id, code },
    }),
  logout: () => request<{ ok: boolean }>('/api/v1/auth/logout', { method: 'POST' }),
  me: () => request<{ admin: AdminAccount; csrf_token: string }>('/api/v1/auth/me'),
  patchMe: (telegram_id: number | null) =>
    request<{ admin: AdminAccount }>('/api/v1/auth/me', { method: 'PATCH', body: { telegram_id } }),

  listSessions: () => request<{ sessions: WebSession[]; current_id: string }>('/api/v1/auth/sessions'),
  deleteSession: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  deleteAllSessions: () => request<{ ok: boolean }>('/api/v1/auth/sessions', { method: 'DELETE' }),
  totpEnroll: () => request<{ secret: string; otpauth_uri: string }>('/api/v1/auth/totp/enroll', { method: 'POST' }),
  totpEnable: (code: string) =>
    request<{ totp_enabled: boolean }>('/api/v1/auth/totp/enable', { method: 'POST', body: { code } }),
  totpDisable: () => request<{ totp_enabled: boolean }>('/api/v1/auth/totp/disable', { method: 'POST' }),

  listNodes: () => request<{ nodes: NodeItem[]; default_agent_url?: string }>('/api/v1/nodes'),
  enrolNode: (body: { name: string; role: string; engine: string; endpoint: string; safe_merge: boolean; rotate_token?: boolean }) =>
    request<{ node: NodeItem; agent_token: string }>('/api/v1/nodes/enrol', { method: 'POST', body }),
  sshProbeNode: (body: { host: string; port: number; user: string; password?: string; private_key_pem?: string }) =>
    request<SSHProbeResult>('/api/v1/nodes/ssh/probe', { method: 'POST', body }),
  sshBootstrapNode: (body: {
    name: string;
    role: string;
    engine: string;
    safe_merge: boolean;
    endpoint?: string;
    host: string;
    port: number;
    user: string;
    password?: string;
    private_key_pem?: string;
    expected_host_key_sha256: string;
    control_plane_url: string;
    auto_harden?: boolean;
    auto_setup_awg?: boolean;
    awg_engine?: 'kernel' | 'userspace';
    upgrade_kernel_and_reboot?: boolean;
    awg_port?: number;
    awg_i1?: string;
    target_exit_node_id?: string;
  }) => request<{ node: NodeItem; turnkey?: Record<string, unknown> }>('/api/v1/nodes/ssh/bootstrap', { method: 'POST', body }),
  patchNode: (
    id: string,
    body: { name?: string; endpoint?: string; status?: string; poll_interval_sec?: number; safe_merge?: boolean }
  ) => request<NodeItem>(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  patchNodeProtocol: (id: string, body: { mtu?: number; extra_params: Record<string, string> }) =>
    request<{ ok: boolean; node_id: string; extra_params?: Record<string, string>; mtu?: number }>(
      `/api/v1/nodes/${encodeURIComponent(id)}/protocol`,
      { method: 'PATCH', body }
    ),
  hardenNode: (id: string) =>
    request<{ hardening_profile: string; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(id)}/harden`,
      { method: 'POST' }
    ),
  reconcileNode: (id: string) =>
    request<{ desired_generation: number }>(`/api/v1/nodes/${encodeURIComponent(id)}/reconcile`, { method: 'POST' }),
  upgradeNodeAgent: (id: string, version?: string) =>
    request<{ node_id: string; target_version: string; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(id)}/upgrade-agent`,
      { method: 'POST', body: version ? { version } : {} }
    ),
  setupNodeAWG: (
    id: string,
    body: {
      mode?: 'parallel' | 'inplace';
      engine?: 'kernel' | 'userspace';
      upgrade_kernel_and_reboot?: boolean;
      interface_name?: string;
      listen_port?: number;
      subnet_prefix?: string;
      i1?: string;
      allowed_sources?: string[];
    }
  ) =>
    request<{
      request_id: string;
      engine?: string;
      interface_name: string;
      listen_port: number;
      subnet_prefix: string;
      desired_generation: number;
      i1_warning?: string;
    }>(`/api/v1/nodes/${encodeURIComponent(id)}/setup-awg`, { method: 'POST', body }),
  hardenNodeSSH: (
    id: string,
    body: { disable_password_auth: boolean; ssh_port?: number; authorized_key?: string }
  ) =>
    request<{ request_id: string; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(id)}/harden-ssh`,
      { method: 'POST', body }
    ),
  patchNodeInterface: (
    nodeId: string,
    ifaceName: string,
    body: {
      manage_mode?: 'managed' | 'safe_merge' | 'readonly';
      network_role?: 'vpn' | 'home' | 'roam' | 'infra';
      allowed_sources?: string[];
    }
  ) =>
    request<{ interface: NodeInterface; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/interfaces/${encodeURIComponent(ifaceName)}`,
      { method: 'PATCH', body }
    ),
  rebindNodeCP: (
    nodeId: string,
    body: { new_url: string; new_token?: string; ca_cert_pem?: string; client_cert_pem?: string; client_key_pem?: string }
  ) =>
    request<{ ok: boolean; node_id: string; request_id: string; new_url: string; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/rebind-cp`,
      { method: 'POST', body }
    ),
  rebindFleetCP: (body: {
    new_url: string;
    new_token?: string;
    ca_cert_pem?: string;
    node_ids?: string[];
    exclude_node_ids?: string[];
  }) =>
    request<{
      ok: boolean;
      new_url: string;
      queued: Array<{ node_id: string; name: string; request_id: string; desired_generation: number }>;
      skipped: string[];
    }>('/api/v1/fleet/rebind-cp', { method: 'POST', body }),
  getNodeUplinks: (nodeId: string) =>
    request<{ policy: UplinksPolicy; status: UplinksReport | null }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/uplinks`
    ),
  putNodeUplinks: (nodeId: string, body: UplinksPolicy) =>
    request<{ policy: UplinksPolicy; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/uplinks`,
      { method: 'PUT', body }
    ),
  linkNodeUplink: (
    nodeId: string,
    body: { exit_node_id: string; exit_iface_name?: string; uplink_name?: string; priority?: number; health_target?: string }
  ) =>
    request<{ uplink: UplinkSpec; entry_desired_generation: number; exit_acl_auto_updated: boolean }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/uplinks/link`,
      { method: 'POST', body }
    ),
  switchNodeUplink: (nodeId: string, body: { mode: 'auto' | 'manual'; active?: string }) =>
    request<{ policy: UplinksPolicy; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/uplinks/switch`,
      { method: 'POST', body }
    ),
  getSmartEntryCatalog: () => request<{ catalog: ULMCatalogItem[] }>('/api/v1/smart-entry/catalog'),
  getNodeSmartEntry: (nodeId: string) =>
    request<{ policy: SmartEntryPolicy; status: SmartEntryStatus | null }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/smart-entry`
    ),
  putNodeSmartEntry: (nodeId: string, body: SmartEntryPolicy) =>
    request<{ policy: SmartEntryPolicy; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/smart-entry`,
      { method: 'PUT', body }
    ),
  syncNodeSmartEntry: (nodeId: string) =>
    request<{ ok: boolean; sync_nonce: string; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/smart-entry/sync`,
      { method: 'POST', body: {} }
    ),
  probeNodeSmartEntry: (nodeId: string, domain: string) =>
    request<{ input: string; route: 'vpn' | 'bypass' | 'direct'; list: string; enabled: boolean }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/smart-entry/probe`,
      { method: 'POST', body: { domain } }
    ),
  previewULMList: (url: string) =>
    request<ULMPreviewResult>('/api/v1/tools/ulm-preview', { method: 'POST', body: { url } }),
  getNodeMesh: (nodeId: string) =>
    request<{ policy: MeshPolicy; routed_hints: MeshRoutedHint[] }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/mesh`
    ),
  putNodeMesh: (nodeId: string, body: MeshPolicy) =>
    request<{ policy: MeshPolicy; desired_generation: number }>(
      `/api/v1/nodes/${encodeURIComponent(nodeId)}/mesh`,
      { method: 'PUT', body }
    ),
  migrateNodeConfigs: (id: string, mode: 'rerender' | 'rotate_keys' = 'rerender') =>
    request<MigrateSummary>(`/api/v1/nodes/${encodeURIComponent(id)}/migrate-configs`, {
      method: 'POST',
      body: { mode },
    }),
  awg31UpgradeScript: (
    id: string,
    body: {
      mode: 'parallel' | 'inplace';
      engine?: 'kernel' | 'userspace';
      upgrade_kernel_and_reboot?: boolean;
      interface_name?: string;
      listen_port?: number;
      subnet_prefix?: string;
      i1?: string;
      allowed_sources?: string[];
    }
  ) =>
    request<AWG31UpgradePlan>(`/api/v1/nodes/${encodeURIComponent(id)}/awg31-upgrade-script`, {
      method: 'POST',
      body,
    }),
  migrateLegacy: (
    id: string,
    body: { legacy_interface?: string; disable_legacy?: boolean; notify_telegram?: boolean }
  ) =>
    request<MigrateLegacySummary>(`/api/v1/nodes/${encodeURIComponent(id)}/migrate-legacy`, {
      method: 'POST',
      body,
    }),
  deleteNode: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listRelays: () => request<{ relays: RelayForward[] }>('/api/v1/relays'),
  createRelay: (body: Partial<RelayForward>) => request<RelayForward>('/api/v1/relays', { method: 'POST', body }),
  patchRelay: (id: string, body: { label?: string; region?: string; is_default?: boolean; enabled?: boolean }) =>
    request<RelayForward>(`/api/v1/relays/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  deleteRelay: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/relays/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  relayScript: (body: { protocol: string; listen_port: number; target_host: string; target_port: number }) =>
    request<{ script: string; ulm_feed_url: string }>('/api/v1/relays/script', { method: 'POST', body }),
  smartEntryScript: (body: { exit_host: string; exit_port: number; feed_base_url?: string; list_ids?: string[] }) =>
    request<{ script: string; ulm_feed_url: string; lists: string[] }>('/api/v1/relays/smart-entry/script', {
      method: 'POST',
      body,
    }),

  listPeers: (params = '') => request<{ peers: Peer[]; total: number; month?: string }>(`/api/v1/peers${params}`),
  createPeer: (body: {
    user_id?: string;
    node_id: string;
    interface_name?: string;
    protocol?: 'awg' | 'xray';
    name: string;
    device_type: 'standard' | 'router';
    routed_cidrs?: string;
    tunnel_mode?: 'full' | 'split';
    split_cidrs?: string;
    expiry_days?: number;
    notify_telegram?: boolean;
  }) => request<PeerDetailResponse & { notified?: boolean }>('/api/v1/peers', { method: 'POST', body }),
  getPeer: (id: string) => request<PeerDetailResponse>(`/api/v1/peers/${encodeURIComponent(id)}`),
  patchPeer: (
    id: string,
    body: {
      name?: string;
      status?: string;
      device_type?: 'standard' | 'router' | 'infra';
      routed_cidrs?: string;
      expires_at?: string;
      extend_days?: number;
    }
  ) => request<Peer>(`/api/v1/peers/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  deletePeer: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/peers/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  getPeerShare: (id: string) => request<PeerShareInfo>(`/api/v1/peers/${encodeURIComponent(id)}/share`),
  issuePeerShare: (id: string, ttl_hours = 168) =>
    request<{ share_path: string; created_at: string; expires_at?: string }>(
      `/api/v1/peers/${encodeURIComponent(id)}/share`,
      { method: 'POST', body: { ttl_hours } }
    ),
  revokePeerShare: (id: string) =>
    request<{ revoked: number }>(`/api/v1/peers/${encodeURIComponent(id)}/share`, { method: 'DELETE' }),
  reissuePeer: (id: string, mode: 'rerender' | 'rotate_keys' = 'rerender') =>
    request<PeerDetailResponse>(`/api/v1/peers/${encodeURIComponent(id)}/reissue`, {
      method: 'POST',
      body: { mode },
    }),
  transferPeer: (id: string, body: { user_id?: string; telegram_id?: number; notify_telegram?: boolean }) =>
    request<{ peer: Peer; user: User; notified: boolean }>(`/api/v1/peers/${encodeURIComponent(id)}/transfer`, {
      method: 'POST',
      body,
    }),
  clientApps: () => request<ClientAppsResponse>('/api/v1/client-apps'),

  listUsers: (q = '') =>
    request<{ users: User[]; total: number; month?: string }>(`/api/v1/users${q ? `?q=${encodeURIComponent(q)}` : ''}`),
  createUser: (body: {
    username: string;
    first_name: string;
    telegram_id?: number;
    max_configs?: number;
    language?: string;
    is_admin?: boolean;
  }) => request<User>('/api/v1/users', { method: 'POST', body }),
  patchUser: (
    id: string,
    body: {
      username?: string;
      first_name?: string;
      language?: string;
      telegram_id?: number;
      clear_telegram_id?: boolean;
      max_configs?: number;
      clear_max_configs?: boolean;
      is_admin?: boolean;
    }
  ) => request<User>(`/api/v1/users/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  deleteUser: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  rotateUserApiKey: (id: string) =>
    request<{ api_key: string }>(`/api/v1/users/${encodeURIComponent(id)}/api-key`, { method: 'POST' }),

  listInvites: () => request<InvitesResponse>('/api/v1/invites'),
  createInvite: (body: {
    label?: string;
    node_id?: string;
    device_type?: 'standard' | 'router';
    tunnel_mode?: 'full' | 'split';
    peer_expiry_days?: number;
    max_uses?: number;
    max_configs_per_user?: number;
    expires_in_hours?: number;
  }) =>
    request<{ invite: Invite; bot_username?: string; public_base_url?: string }>('/api/v1/invites', {
      method: 'POST',
      body,
    }),
  listInviteRedemptions: (id: string) =>
    request<{ redemptions: InviteRedemption[] }>(`/api/v1/invites/${encodeURIComponent(id)}/redemptions`),
  revokeInvite: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/invites/${encodeURIComponent(id)}/revoke`, { method: 'POST' }),
  deleteInvite: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/invites/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listRequests: (status = '') =>
    request<{ requests: VPNRequest[] }>(`/api/v1/requests${status ? `?status=${encodeURIComponent(status)}` : ''}`),
  updateRequest: (id: string, status: 'approved' | 'rejected', reason = '', node_id = '') =>
    request<VPNRequest>(`/api/v1/requests/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: { status, reason, node_id: node_id || undefined },
    }),

  listTickets: (status = '') =>
    request<{ tickets: Ticket[] }>(`/api/v1/tickets${status ? `?status=${encodeURIComponent(status)}` : ''}`),
  getTicket: (id: string) => request<Ticket>(`/api/v1/tickets/${encodeURIComponent(id)}`),
  replyTicket: (id: string, body: string) =>
    request<TicketMessage>(`/api/v1/tickets/${encodeURIComponent(id)}/messages`, { method: 'POST', body: { body } }),
  patchTicket: (id: string, status: 'open' | 'closed') =>
    request<{ ok: boolean }>(`/api/v1/tickets/${encodeURIComponent(id)}`, { method: 'PATCH', body: { status } }),

  analyticsHistory: (days = 30) =>
    request<{ snapshots: TrafficSnapshot[] }>(`/api/v1/analytics/history?days=${days}`),
  listEvents: (limit = 40) => request<{ events: FleetEvent[] }>(`/api/v1/events?limit=${limit}`),
  listAuditLogs: (action = '') =>
    request<{ logs: AuditLog[]; total: number }>(
      `/api/v1/audit-logs?limit=60${action ? `&action=${encodeURIComponent(action)}` : ''}`
    ),
  listSettings: () => request<{ settings: Record<string, string> }>('/api/v1/settings'),
  updateSettings: (settings: Record<string, string>) =>
    request<{ ok: boolean }>('/api/v1/settings', { method: 'PUT', body: settings }),
  getDomainSettings: () => request<DomainSettings>('/api/v1/settings/domain'),
  checkDomain: (domain: string) =>
    request<DomainCheckResult>('/api/v1/settings/domain/check', { method: 'POST', body: { domain } }),
  applyDomain: (body: { domain: string; public_sub_only: boolean; update_public_url?: boolean }) =>
    request<{ ok: boolean; domain: string; public_sub_only: boolean; restart_scheduled: boolean }>(
      '/api/v1/settings/domain/apply',
      { method: 'POST', body }
    ),
  getMTLSSettings: () => request<MTLSSettings>('/api/v1/settings/mtls'),
  putMTLSSettings: (body: { enabled: boolean; addr?: string }) =>
    request<{ ok: boolean; enabled: boolean; addr: string; restart_scheduled: boolean }>('/api/v1/settings/mtls', {
      method: 'PUT',
      body,
    }),
  botStatus: () => request<BotStatus>('/api/v1/bot/status'),
  backupNow: () => request<{ backup: string }>('/api/v1/maintenance/backup', { method: 'POST' }),
  listBackups: () => request<{ backups: BackupFileInfo[] }>('/api/v1/maintenance/backups'),
  getS3Backup: () => request<S3BackupSettings>('/api/v1/maintenance/s3'),
  updateS3Backup: (body: {
    enabled: boolean;
    endpoint: string;
    region: string;
    bucket: string;
    prefix: string;
    access_key_id: string;
    secret_access_key?: string;
    path_style: boolean;
    schedule: 'off' | 'daily' | 'weekly';
    keep_last: number;
    passphrase?: string;
    clear_passphrase?: boolean;
  }) => request<S3BackupSettings>('/api/v1/maintenance/s3', { method: 'PUT', body }),
  testS3Backup: (body?: {
    endpoint?: string;
    region?: string;
    bucket?: string;
    prefix?: string;
    access_key_id?: string;
    secret_access_key?: string;
    path_style?: boolean;
  }) => request<{ ok: boolean; bucket: string }>('/api/v1/maintenance/s3/test', { method: 'POST', body: body ?? {} }),
  uploadS3Backup: () => request<S3BackupUploadResult>('/api/v1/maintenance/s3/upload', { method: 'POST' }),
  deleteBackup: (name: string) =>
    request<{ ok: boolean }>(`/api/v1/maintenance/backups/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  exportBackup: async (passphrase: string): Promise<{ blob: Blob; filename: string }> => {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' };
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken;
    const res = await fetch('/api/v1/maintenance/backup/export', {
      method: 'POST',
      credentials: 'same-origin',
      headers,
      body: JSON.stringify({ passphrase }),
    });
    if (!res.ok) {
      const err = (await res.json().catch(() => ({}))) as { error?: string };
      throw new ApiError(res.status, err.error || `HTTP ${res.status}`);
    }
    const filename = res.headers.get('X-Nezia-Backup-Filename') || 'nezia-backup.tar.gz';
    return { blob: await res.blob(), filename };
  },
  verifyBackup: async (file: File, passphrase: string): Promise<{ valid: boolean; manifest: BackupManifest }> => {
    const fd = new FormData();
    fd.append('file', file);
    if (passphrase) fd.append('passphrase', passphrase);
    const headers: Record<string, string> = {};
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken;
    const res = await fetch('/api/v1/maintenance/backup/verify', {
      method: 'POST',
      credentials: 'same-origin',
      headers,
      body: fd,
    });
    const data = (await res.json().catch(() => ({}))) as { valid?: boolean; manifest?: BackupManifest; error?: string };
    if (!res.ok) throw new ApiError(res.status, data.error || `HTTP ${res.status}`);
    return { valid: Boolean(data.valid), manifest: data.manifest! };
  },
  restoreBackup: async (
    file: File,
    passphrase: string
  ): Promise<{ restored: boolean; restarting: boolean; manifest: BackupManifest }> => {
    const fd = new FormData();
    fd.append('file', file);
    if (passphrase) fd.append('passphrase', passphrase);
    const headers: Record<string, string> = {};
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken;
    const res = await fetch('/api/v1/maintenance/backup/restore', {
      method: 'POST',
      credentials: 'same-origin',
      headers,
      body: fd,
    });
    const data = (await res.json().catch(() => ({}))) as {
      restored?: boolean;
      restarting?: boolean;
      manifest?: BackupManifest;
      error?: string;
    };
    if (!res.ok) throw new ApiError(res.status, data.error || `HTTP ${res.status}`);
    return { restored: Boolean(data.restored), restarting: Boolean(data.restarting), manifest: data.manifest! };
  },
  systemUpdates: () => request<SystemUpdatesResponse>('/api/v1/system/updates'),
  checkSystemUpdates: () => request<SystemUpdatesResponse>('/api/v1/system/updates/check', { method: 'POST' }),
  upgradeControlPlane: (version = '') =>
    request<{ node_id: string; node_name: string; target_version: string; desired_generation: number }>(
      '/api/v1/system/updates/upgrade-control-plane',
      { method: 'POST', body: version ? { version } : {} }
    ),
  generateCPS: (preset: 'quic' | 'dtls' | 'dns' | 'stun' = 'dtls', sni = '') =>
    request<{ i1: string; preset: string; sni?: string; bytes: number; warning?: string }>('/api/v1/tools/cps-generate', {
      method: 'POST',
      body: { preset, sni },
    }),
  fleetDoctor: () => request<FleetDoctorReport>('/api/v1/fleet/doctor'),
  createFleetLink: (body: {
    from_node: string;
    to_node: string;
    role: 'primary-exit' | 'backup-exit' | 'mesh';
    preset?: 'dtls' | 'quic';
    priority?: number;
    exit_iface_name?: string;
    uplink_name?: string;
    auto_stealth_acl?: boolean;
    create_infra_iface?: boolean;
  }) => request<FleetLinkResult>('/api/v1/fleet/links', { method: 'POST', body }),
  blueprintPresets: () => request<{ presets: BlueprintPreset[] }>('/api/v1/fleet/blueprints/presets'),
  blueprintPlan: (body: Record<string, unknown>) =>
    request<BlueprintPlanResult>('/api/v1/fleet/blueprints/plan', { method: 'POST', body }),
  blueprintApply: (body: Record<string, unknown>) =>
    request<BlueprintApplyResult>('/api/v1/fleet/blueprints/apply', { method: 'POST', body }),
};
