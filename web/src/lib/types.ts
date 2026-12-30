export type Lang = 'en' | 'ru';
export type ThemeMode = 'dark' | 'light' | 'auto';
export type RouteName = 'dashboard' | 'nodes' | 'inbox' | 'users' | 'settings';

export interface AdminAccount {
  id: string;
  username: string;
  totp_enabled: boolean;
  telegram_id?: number;
  last_login_at?: string;
  created_at: string;
}

export interface WebSession {
  id: string;
  admin_id: string;
  ip_address: string;
  user_agent: string;
  expires_at: string;
  last_seen: string;
  created_at: string;
}

export interface BotStatus {
  enabled: boolean;
  running: boolean;
  bot_username?: string;
  last_error?: string;
  started_at?: string;
}

export interface NodeInterface {
  id: string;
  node_id: string;
  name: string;
  protocol: 'awg' | 'xray';
  engine: string;
  container_name?: string;
  config_path?: string;
  listen_port: number;
  subnet_prefix: string;
  client_params?: {
    manage_mode?: 'managed' | 'safe_merge' | 'readonly';
    network_role?: 'vpn' | 'home' | 'roam' | 'infra';
    protocol_mode?: string;
    tool?: string;
  };
  allowed_sources?: string[];
  adopted: boolean;
  is_primary: boolean;
  rx_bytes: number;
  tx_bytes: number;
  peer_count: number;
}

export interface MeshRule {
  from_iface: string;
  to_iface: string;
  dest_cidrs?: string[];
}

export interface MeshPolicy {
  mss_clamping: boolean;
  p2p_ifaces?: string[];
  bridges?: MeshRule[];
}

export interface MeshRoutedHint {
  interface_name: string;
  peer_name: string;
  cidr: string;
}

export interface SystemAudit {
  kernel_version?: string;
  running_kernel?: string;
  candidate_kernel?: string;
  kernel_headers_available?: boolean;
  awg_kmod_loaded?: boolean;
  awg_kmod_version?: string;
  bbr_enabled?: boolean;
  cve_2026_98432_protected?: boolean;
  ssh_port?: number;
  ssh_password_auth_off?: boolean;
  ssh_authorized_keys_count?: number;
  fail2ban_active?: boolean;
  swap_total_mb?: number;
  dpkg_clean?: boolean;
  docker_present?: boolean;
  cpu_percent?: number;
  load_avg_1?: number;
  ram_used_mb?: number;
  ram_total_mb?: number;
  ram_percent?: number;
  disk_free_gb?: number;
  disk_total_gb?: number;
  disk_percent?: number;
  uptime_sec?: number;
  critical_issues?: string[];
  issues?: string[];
}

export interface VPNInstanceAudit {
  name: string;
  runtime: string;
  protocol: string;
  listen_port?: number;
  peers_count?: number;
  online_peers?: number;
  rx_bytes?: number;
  tx_bytes?: number;
  last_handshake?: number;
  errors?: string[];
  warnings?: string[];
}

export interface NodeAudit {
  score?: 'optimal' | 'warning' | 'critical' | number;
  system?: SystemAudit;
  instances?: VPNInstanceAudit[];
}

export interface NodeItem {
  id: string;
  name: string;
  role: 'standalone' | 'entry' | 'exit' | 'relay';
  status: 'active' | 'draining' | 'offline';
  engine: 'auto' | 'kernel' | 'userspace' | 'docker';
  safe_merge: boolean;
  endpoint: string;
  agent_version: string;
  poll_interval_sec: number;
  desired_generation: number;
  reported_generation: number;
  hardening_profile: string;
  last_audit?: NodeAudit;
  last_seen_at?: string;
  interfaces?: NodeInterface[];
  is_control_plane?: boolean;
  peer_count?: number;
  awg_setup_error?: string;
}

export interface SSHProbeResult {
  host_key_sha256: string;
  os: string;
  kernel: string;
  candidate_kernel?: string;
  kernel_headers_available?: boolean;
  arch: string;
  ram_mb: number;
  has_awg_kmod: boolean;
  has_docker: boolean;
  amnezia_containers: string[];
  host_awg_interfaces: string[];
  has_agent: boolean;
  recommended_engine: 'auto' | 'kernel' | 'userspace' | 'docker';
  recommended_safe_merge: boolean;
}

export interface RelayForward {
  id: string;
  relay_node_id?: string;
  target_node_id: string;
  protocol: 'udp' | 'tcp';
  listen_host: string;
  listen_port: number;
  target_port: number;
  region: string;
  label: string;
  is_default: boolean;
  enabled: boolean;
  rx_bytes: number;
  tx_bytes: number;
  packets: number;
}

export interface Peer {
  id: string;
  user_id: string;
  node_id: string;
  interface_name: string;
  protocol: 'awg' | 'xray';
  client_id: string;
  name: string;
  status: 'active' | 'provisioning' | 'disabled' | 'expired';
  origin: 'managed' | 'adopted';
  device_type: 'standard' | 'router' | 'infra';
  public_key?: string;
  allowed_ips?: string;
  routed_cidrs?: string;
  protocol_profile?: string;
  params_hash?: string;
  config_stale?: boolean;
  pending_generation: number;
  traffic_rx: number;
  traffic_tx: number;
  month_rx: number;
  month_tx: number;
  last_handshake_at?: string;
  expires_at?: string;
  created_at: string;
}

export interface PeerDetailResponse {
  peer: Peer;
  month?: string;
  vpn_uri: string;
  has_conf: boolean;
  has_double_dash: boolean;
  qr_allowed: boolean;
}

export interface PeerShareInfo {
  active: boolean;
  created_at?: string;
  expires_at?: string;
  access_count?: number;
  last_accessed_at?: string;
}

export interface User {
  id: string;
  telegram_id?: number;
  username: string;
  first_name: string;
  language: string;
  is_admin: boolean;
  max_configs?: number;
  rejected_count: number;
  peer_count: number;
  month_rx: number;
  month_tx: number;
  created_at: string;
}

export interface Invite {
  id: string;
  code: string;
  label: string;
  node_id?: string;
  interface_name?: string;
  device_type: 'standard' | 'router' | 'infra';
  tunnel_mode: 'full' | 'split';
  peer_expiry_days: number;
  max_uses: number;
  used_count: number;
  max_configs_per_user?: number;
  expires_at?: string;
  revoked_at?: string;
  created_by?: string;
  created_at: string;
}

export interface InviteRedemption {
  id: string;
  invite_id: string;
  user_id: string;
  peer_id: string;
  user_label?: string;
  peer_name?: string;
  redeemed_at: string;
}

export interface InvitesResponse {
  invites: Invite[];
  bot_username?: string;
  public_base_url?: string;
}

export interface VPNRequest {
  id: string;
  user_id: string;
  node_id?: string;
  protocol: 'awg' | 'xray';
  device_type: 'standard' | 'router';
  label: string;
  status: 'pending' | 'approved' | 'rejected';
  reason?: string;
  peer_id?: string;
  created_at: string;
}

export interface TicketMessage {
  id: string;
  ticket_id: string;
  sender: 'user' | 'admin';
  body: string;
  created_at: string;
}

export interface Ticket {
  id: string;
  user_id: string;
  category: string;
  subject: string;
  status: 'open' | 'closed';
  messages?: TicketMessage[];
  created_at: string;
  updated_at: string;
}

export interface TrafficSnapshot {
  id: number;
  node_id: string;
  total_rx: number;
  total_tx: number;
  active_peers: number;
  captured_at: string;
}

export interface FleetEvent {
  id: number;
  node_id?: string;
  severity: 'info' | 'warn' | 'crit';
  kind: string;
  message: string;
  created_at: string;
}

export interface AuditLog {
  id: number;
  actor_id: string;
  contour: string;
  action: string;
  target_id?: string;
  created_at: string;
}

export interface SSEEvent {
  type: string;
  node_id?: string;
  target_id?: string;
  severity?: string;
  message?: string;
  timestamp: string;
}

export interface LegacyInterfaceInfo {
  name: string;
  container?: string;
  engine: string;
  mode: string;
  listen_port: number;
  peer_count: number;
  disable_cmd: string;
}

export interface AWG31UpgradePlan {
  mode: 'parallel' | 'inplace';
  engine?: 'kernel' | 'userspace';
  upgrade_kernel_and_reboot?: boolean;
  interface_name: string;
  listen_port: number;
  subnet_prefix: string;
  header_protection_key: string;
  i1?: string;
  params: Record<string, string>;
  script: string;
  i1_generator_url?: string;
  i1_warning?: string;
}

export interface MigratedPeerDelivery {
  peer_id: string;
  source_peer_id: string;
  user_id: string;
  telegram_id?: number;
  name: string;
  allowed_ips: string;
  vpn_uri: string;
  share_text_ru: string;
  share_text_en: string;
  notified: boolean;
}

export interface MigrateLegacySummary {
  node_id: string;
  legacy_interface: string;
  target_interface?: string;
  migrated: number;
  skipped: number;
  disabled_legacy: number;
  disable_cmd?: string;
  deliveries?: MigratedPeerDelivery[];
}

export interface NodeUpdateStatus {
  node_id: string;
  node_name: string;
  role: string;
  engine: string;
  agent_version: string;
  agent_outdated: boolean;
  agent_can_ota?: boolean;
  agent_upgrade_pending?: string;
  agent_upgrade_error?: string;
  target_agent_version?: string;
  agent_upgrade_cmd: string;
  protocol_mode: string;
  kmod_version?: string;
  protocol_status: 'current' | 'upgrade_recommended' | 'legacy' | 'unknown';
  protocol_advice?: string[];
  protocol_upgrade_hint?: string;
  stale_peers_count?: number;
  has_legacy?: boolean;
  has_modern_target?: boolean;
  modern_interface?: string;
  legacy_interfaces?: LegacyInterfaceInfo[];
  extra_params?: Record<string, string>;
}

export interface ProtocolProfileSpec {
  id: string;
  label: string;
  protocol: string;
  schema_version: string;
  migration_strategy: 'rerender' | 'rotate_keys';
  min_client_version: string;
  deprecated: boolean;
  notes: string;
}

export interface ClientAppLink {
  os?: 'ios' | 'android' | 'desktop' | 'router';
  platform: string;
  platform_ru?: string;
  url: string;
  url_ru?: string;
}

export interface ClientApp {
  id: string;
  name: string;
  priority: number;
  recommended?: boolean;
  platforms?: Array<'ios' | 'android' | 'desktop' | 'router'>;
  tag_en: string;
  tag_ru: string;
  note_en: string;
  note_ru: string;
  links: ClientAppLink[];
}

export interface ClientAppsResponse {
  apps: ClientApp[];
  share_text_ru: string;
  share_text_en: string;
  protocol_profiles?: ProtocolProfileSpec[];
}

export interface MigrateSummary {
  node_id: string;
  mode: string;
  migrated: number;
  skipped: number;
  total: number;
}

export interface BackupFileInfo {
  name: string;
  size_bytes: number;
  encrypted: boolean;
  created_at: string;
}

export interface BackupManifest {
  format_version: number;
  created_at: string;
  nezia_version: string;
  encrypted: boolean;
  files: Record<string, string>;
  nodes_count?: number;
  peers_count?: number;
  users_count?: number;
}

export interface S3BackupSettings {
  enabled: boolean;
  endpoint: string;
  region: string;
  bucket: string;
  prefix: string;
  access_key_id: string;
  has_secret_key: boolean;
  path_style: boolean;
  schedule: 'off' | 'daily' | 'weekly';
  keep_last: number;
  has_passphrase: boolean;
  last_at?: string;
  last_key?: string;
  last_error?: string;
}

export interface S3BackupUploadResult {
  key: string;
  filename: string;
  size_bytes: number;
  encrypted: boolean;
  pruned: number;
}

export interface DomainSettings {
  active_domain: string;
  configured_domain: string;
  managed_by_env: boolean;
  public_sub_only: boolean;
  public_url: string;
  server_ip: string;
  can_bind_443: boolean;
  cert_status: 'disabled' | 'pending' | 'active';
  cert_expires_at?: string;
  cert_issuer?: string;
  vpn_url?: string;
  vpn_ip?: string;
  vpn_interfaces?: string[];
  loopback_addr?: string;
  ssh_port?: number;
  ssh_tunnel_cmd?: string;
  mtls_addr?: string;
}

export interface DomainCheckResult {
  valid: boolean;
  domain: string;
  resolved_ips?: string[];
  expected_ip?: string;
  dns_matches: boolean;
  can_bind_443: boolean;
  provider_hint?: string;
  warnings?: string[];
}

export interface SystemUpdatesResponse {
  check_enabled: boolean;
  check_status: 'ok' | 'disabled' | 'unreachable';
  checked_at?: string;
  has_action: boolean;
  has_legacy?: boolean;
  control_plane: {
    current_version: string;
    latest_version?: string;
    update_available: boolean;
    can_ota?: boolean;
    ota_node_name?: string;
    upgrade_pending?: string;
    upgrade_error?: string;
    release_url?: string;
    published_at?: string;
    notes?: string;
    upgrade_cmd: string;
  };
  protocol_standard: {
    target_profile: string;
    target_label: string;
    min_awg_kmod_version: string;
    recommended_awg_go_tag: string;
  };
  protocol_profiles?: ProtocolProfileSpec[];
  nodes: NodeUpdateStatus[];
}

export interface MTLSSettings {
  enabled: boolean;
  active_addr: string;
  configured_addr: string;
  managed_by_env: boolean;
  port: number;
  server_ip: string;
  recommended_url: string;
  firewall_active: boolean;
  allowed_ips?: string[];
  cert_sans?: string[];
  cert_expires_at?: string;
}

export interface UplinkSpec {
  name: string;
  exit_node_id?: string;
  exit_iface_name?: string;
  priority: number;
  managed: boolean;
  enabled: boolean;
  health_target?: string;
  assigned_ip?: string;
  exit_endpoint?: string;
  exit_public_key?: string;
  entry_public_key?: string;
  exit_peer_id?: string;
}

export interface UplinksPolicy {
  enabled: boolean;
  mode: 'auto' | 'manual';
  manual_active?: string;
  routing_table: number;
  fwmark: string;
  kill_switch: boolean;
  check_interval_sec: number;
  fail_threshold: number;
  recover_threshold: number;
  uplinks?: UplinkSpec[];
}

export interface UplinkStatus {
  name: string;
  exit_node_id?: string;
  priority: number;
  state: 'up' | 'down' | 'provisioning' | 'disabled';
  active: boolean;
  rtt_ms?: number;
  last_handshake_sec?: number;
  public_key?: string;
  last_error?: string;
}

export interface UplinksReport {
  enabled: boolean;
  mode: string;
  active_uplink?: string;
  kill_switch_active: boolean;
  last_switch_at?: string;
  failovers_24h?: number;
  uplinks?: UplinkStatus[];
}

export interface ULMCatalogItem {
  id: string;
  name: string;
  category: string;
  description: string;
  description_ru: string;
  url: string;
  route_id: number;
  default_enabled: boolean;
  tier: 'builtin' | 'community';
}

export interface ExternalListSpec {
  id: string;
  name: string;
  url: string;
  route_id: number;
  enabled: boolean;
}

export interface SmartEntryPolicy {
  enabled: boolean;
  client_ifaces?: string[];
  dns_port?: number;
  block_dot: boolean;
  block_vpn_aaaa: boolean;
  direct_upstreams?: string[];
  vpn_upstreams?: string[];
  enabled_lists?: string[];
  external_lists?: ExternalListSpec[];
  custom_vpn?: string[];
  custom_bypass?: string[];
  sync_interval_hours?: number;
  sync_nonce?: string;
}

export interface DNSQueryEvent {
  time: string;
  domain: string;
  route: 'vpn' | 'bypass' | 'direct';
  list?: string;
  source: 'cache' | 'upstream' | 'stale';
  ips?: string[];
  took_ms: number;
}

export interface SmartEntryStatus {
  enabled: boolean;
  dns_running: boolean;
  dns_listen_addr?: string;
  brain_nft_active: boolean;
  queries_total: number;
  cache_hit_pct: number;
  vpn_domains: number;
  bypass_domains: number;
  vpn_cidrs: number;
  bypass_cidrs: number;
  vpn_dst_live_count: number;
  last_sync_at?: string;
  last_sync_error?: string;
  list_counts?: Record<string, number>;
  recent_queries?: DNSQueryEvent[];
}

export interface ULMPreviewResult {
  normalized_url: string;
  domains_count: number;
  cidrs_count: number;
  sample_domains: string[];
  sample_cidrs: string[];
  warnings?: string[];
}

export interface DoctorCheck {
  stage: string;
  status: 'pass' | 'warn' | 'fail' | 'skip';
  title: string;
  detail: string;
  hint?: string;
}

export interface NodeDoctorReport {
  node_id: string;
  node_name: string;
  role: string;
  status: 'pass' | 'warn' | 'fail';
  agent_version?: string;
  checks: DoctorCheck[];
}

export interface FleetDoctorReport {
  generated_at: string;
  cp_version: string;
  status: 'pass' | 'warn' | 'fail';
  summary: { pass: number; warn: number; fail: number };
  nodes: NodeDoctorReport[];
}

export interface FleetLinkResult {
  status: 'linked' | 'provisioning_target_iface' | 'mesh_configured';
  role: string;
  from_node: string;
  to_node: string;
  target_iface?: string;
  target_desired_generation?: number;
  entry_desired_generation?: number;
  exit_acl_auto_updated?: boolean;
  message: string;
}

export interface BlueprintPreset {
  id: string;
  name: string;
  name_ru: string;
  description: string;
  description_ru: string;
}

export interface BlueprintPlanStep {
  action: 'create' | 'update' | 'noop' | 'warn';
  target: string;
  kind: string;
  detail: string;
}

export interface BlueprintPlanResult {
  scenario?: string;
  summary: { create: number; update: number; noop: number; warn: number };
  steps: BlueprintPlanStep[];
}

export interface BlueprintApplyResult {
  plan: BlueprintPlanResult;
  applied: number;
  failed: number;
  results: Array<{ target: string; kind: string; ok: boolean; detail: string }>;
}
