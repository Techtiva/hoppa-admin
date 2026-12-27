// Shapes returned by the Go core API (server/core/api.go).

export interface Permissions {
  admin: boolean;
  connect: boolean;
  reveal_pin: boolean;
  edit_devices: boolean;
  view_all_sessions: boolean;
  all_devices: boolean;
  /** Only true while the AI assistant is switched on (Administration > AI assistant). */
  use_ai: boolean;
  /** Only true while screenshots are switched on as well. */
  ai_screenshot: boolean;
  device_groups: number[];
}

export type LoginMethod = 'local' | 'ldap' | 'saml' | 'oidc';

/** One of a user's roles; source says who gave it. */
export interface RoleRef {
  id: number;
  name: string;
  /** manual: set by an administrator; ldap: LDAP groups; sso: SAML/OIDC group claims */
  source: 'manual' | 'ldap' | 'sso';
}

export interface Me {
  id: number;
  username: string;
  name: string;
  email: string;
  role: string;
  /** All role names, comma separated. */
  role_name: string;
  roles: RoleRef[];
  label: string;
  /** password, ldap, saml, oidc or entra */
  auth_method: string;
  permissions: Permissions;
  /** The first-run admin/admin account: may only create the first administrator. */
  setup: boolean;
  /** A local account (username and password): can change its password. */
  local: boolean;
  version: string;
  pin_reveal: boolean;
  ai_enabled: boolean;
  ai_screenshots: boolean;
}

export interface Role {
  id: number;
  key: string;
  name: string;
  idp_groups: string;
  is_admin: boolean;
  all_devices: boolean;
  can_connect: boolean;
  can_reveal_pin: boolean;
  can_edit_devices: boolean;
  can_view_all_sessions: boolean;
  can_use_ai: boolean;
  can_ai_screenshot: boolean;
  device_groups: number[];
  users: number;
}

export interface UserRow {
  id: number;
  username: string;
  email: string;
  name: string;
  roles: RoleRef[];
  /** All role names, comma separated. */
  role_name: string;
  login_methods: LoginMethod[];
  has_password: boolean;
  /** Created and maintained by LDAP sync: name and e-mail come from the directory. */
  ldap_synced: boolean;
  /** LDAP sync has not found the account in the directory since then. */
  ldap_missing_since: string | null;
  /** The method used last. */
  auth_method: string;
  disabled: boolean;
  created_at: string;
  last_login: string | null;
  last_seen: string | null;
  signed_in: boolean;
  active: boolean;
  active_sessions: number;
  device_groups: number[];
}

export interface Notice {
  id: number;
  body: string;
  all_clients: boolean;
  groups: number[];
  from: string;
  created_by_name: string;
  created_at: string;
  expires_at: string;
  revoked_at: string | null;
  delivered: number;
}

export interface Device {
  id: string;
  hostname: string;
  alias: string;
  os: string;
  user: string;
  version: string;
  local_ip: string;
  remote_ip: string;
  notes: string;
  group_id: number | null;
  group_name: string;
  created_at: string;
  last_seen: string | null;
  online: boolean;
  favorite: boolean;
  /** When the newest valid device certificate expires; null: none. */
  cert_expires: string | null;
}

export interface Group {
  id: number;
  name: string;
  devices: number;
}

/** One page of the address book (GET /api/core/devices?limit=…). */
export interface DevicePage {
  devices: Device[];
  total: number;
  online: number;
}

/** Personal display settings ("Min profil"). */
export interface Prefs {
  /** Interface language chosen by the user; empty: the organisation's default. */
  language: string;
  log_show_device: boolean;
  log_show_user: boolean;
  log_show_ip: boolean;
  log_show_duration: boolean;
  log_show_data: boolean;
}

export interface SessionLogPage {
  entries: SessionLogEntry[];
  total: number;
}

export interface SessionLogEntry {
  id: string;
  device_id: string;
  device_name: string;
  user_name: string;
  client_ip: string;
  status: string;
  started_at: string;
  connected_at: string | null;
  ended_at: string | null;
  bytes_up: number;
  bytes_down: number;
}

/** What the sign-in page offers (GET /api/core/auth/methods). */
export interface LoginMethods {
  password: boolean;
  ldap: { enabled: boolean; label: string };
  saml: { enabled: boolean; label: string };
  oidc: { id: string; name: string; type: 'oidc' | 'entra' }[];
  /** The admin/admin setup account exists. */
  setup: boolean;
}

export interface LdapSettings {
  enabled: boolean;
  label: string;
  url: string;
  start_tls: boolean;
  insecure_skip_verify: boolean;
  ca_cert: string;
  bind_dn: string;
  /** Write-only: empty keeps the stored password. */
  bind_password?: string;
  bind_password_set: boolean;
  base_dn: string;
  user_filter: string;
  name_attr: string;
  email_attr: string;
  group_attr: string;
  group_base_dn: string;
  group_filter: string;
  group_name_attr: string;
  username_attr: string;
  sync: LdapSync;
}

export interface LdapSync {
  enabled: boolean;
  interval_minutes: number;
  /** ous: every user under user_ous; groups: the members of user_groups */
  mode: 'ous' | 'groups';
  user_ous: string[];
  user_groups: string[];
  /** Sign-in methods of accounts the sync creates. */
  login_methods: LoginMethod[];
  /** A synced account the directory no longer has, missing_days after the first sync that missed it. */
  missing_action: 'none' | 'disable' | 'delete';
  missing_days: number;
}

export interface LdapSyncStatus {
  at: string;
  ok: boolean;
  error?: string;
  found: number;
  created: number;
  updated: number;
  disabled: number;
  deleted: number;
  enabled: number;
  /** Not in the directory, kept (within the grace period, or the action is none). */
  missing: number;
  skipped: number;
  problems?: string[];
}

export interface LdapSyncPreview {
  ok: boolean;
  error?: string;
  found?: number;
  create?: number;
  update?: number;
  disable?: number;
  delete?: number;
  enable?: number;
  missing?: number;
  skip?: number;
  changes?: {
    action: 'create' | 'update' | 'disable' | 'delete' | 'enable' | 'missing' | 'skip';
    username: string;
    name: string;
    email: string;
    roles: number;
    /** missing: days until the account is disabled or deleted */
    days?: number;
  }[];
}

/** Which Hoppa attribute a SAML/OIDC sign-in is matched on. */
export type MatchAttribute = 'email' | 'username';

export interface SamlSettings {
  enabled: boolean;
  label: string;
  metadata_url: string;
  metadata_xml: string;
  entity_id: string;
  nameid_format: string;
  attr_email: string;
  attr_name: string;
  attr_groups: string;
  match_attribute: MatchAttribute;
  /** Assertion attribute (or NameID); empty: the e-mail attributes or the NameID. */
  match_claim: string;
}

export interface OidcProviderSettings {
  id: string;
  type: 'oidc' | 'entra';
  name: string;
  enabled: boolean;
  issuer: string;
  tenant_id: string;
  client_id: string;
  /** Write-only: empty keeps the stored secret. */
  client_secret?: string;
  client_secret_set: boolean;
  scopes: string;
  groups_claim: string;
  match_attribute: MatchAttribute;
  match_claim: string;
}

export interface AuthSettings {
  password: { enabled: boolean };
  ldap: LdapSettings;
  saml: SamlSettings;
  oidc: OidcProviderSettings[];
}

/** GET /api/core/admin/auth: settings plus what an IdP needs to know about us. */
export interface AuthSettingsPage {
  settings: AuthSettings;
  saml: { entity_id: string; acs_url: string; metadata_url: string; certificate: string };
  oidc_callback: string;
  ldap_sync: LdapSyncStatus | null;
}

export interface LdapTestResult {
  ok: boolean;
  steps: { step: 'connect' | 'bind' | 'search' | 'user'; ok: boolean; error?: string }[];
  users_found?: number;
  user?: { dn: string; username: string; name: string; email: string; groups: string[] };
  roles?: string[];
  /** The Hoppa account this directory user signs in to, if any. */
  account?: { username: string; ldap_allowed: boolean; disabled: boolean };
}

/** The Add/Edit user form. */
export interface AccountInput {
  username: string;
  name: string;
  email: string;
  login_methods: LoginMethod[];
  /** Required with local when no password is set; empty keeps it. */
  password: string;
  /** The roles set by an administrator. */
  roles: number[];
  device_groups: number[];
  disabled: boolean;
}

export interface SamlTestResult {
  ok: boolean;
  error?: string;
  entity_id?: string;
  sso_urls?: string[];
  certificates?: number;
}

export type AiProviderType = 'anthropic' | 'openai' | 'azure' | 'ollama' | 'compatible';

/** One configured AI service in Administration > AI assistant. */
export interface AiProviderSettings {
  id: string;
  type: AiProviderType;
  name: string;
  /** Write-only: sent when changed, never returned. */
  api_key?: string;
  api_key_set: boolean;
  /** Input only: remove the stored key on save. */
  clear_key?: boolean;
  base_url: string;
  /** Azure: the resource name in <resource>.openai.azure.com. */
  resource: string;
  api_version: string;
}

export interface AiModelSettings {
  /** An AiProviderSettings ID. */
  provider: string;
  /** For Azure, the deployment name. */
  model: string;
  label: string;
}

/** Administration > General and > AI assistant. */
export interface SystemSettings {
  pin_reveal: boolean;
  device_retention_days: number;
  notice_from: string;
  agent_certs: { mode: 'off' | 'on' | 'required'; lifetime_days: 30 | 90 | 365 };
  /** Agents may still register with the shared enrollment key. */
  enroll_key_allowed: boolean;
  /** Write-only: a new shared enrollment key; empty keeps the current one. */
  enroll_key?: string;
  enroll_key_set: boolean;
  ai: {
    enabled: boolean;
    screenshots: boolean;
    retention_days: number;
    requests_per_hour: number;
    max_output_tokens: number;
    default_model: string;
    providers: AiProviderSettings[];
    models: AiModelSettings[];
  };
}

export interface AiProviderTest {
  provider: Omit<AiProviderSettings, 'name' | 'api_key_set' | 'clear_key'>;
  model?: string;
}

export interface AiTestResult {
  ok: boolean;
  reply?: string;
  error?: string;
  ms?: number;
}

export interface AiModelList {
  ok: boolean;
  models?: { model: string; label: string }[];
  error?: string;
}

/** Administration > Clients: the agent CA and how many devices have certificates. */
export interface AgentSecurity {
  ca: { subject: string; not_after: string; fingerprint: string } | null;
  devices: number;
  with_cert: number;
  /** Valid, but less than a third of the lifetime left (renewing soon). */
  expiring: number;
  /** Where the shared enrollment key comes from: set here, ENROLL_KEY in .env, or none. */
  enroll_key_source: 'settings' | 'env' | 'none';
}

/** Agent settings an installer writes. 0 means the agent's default. */
export interface AgentOptions {
  pin_length: number;
  keep_pin: boolean;
  fps: number;
  /** Trust only this CA for the server's TLS; empty: the system store. */
  ca_pem: string;
}

export interface InstallerProfile {
  id: number;
  name: string;
  os: string;
  server_url: string;
  group_id: number | null;
  group_name: string;
  /** The enrollment token's last characters. */
  token_hint: string;
  token_expires_at: string | null;
  revoked: boolean;
  uses: number;
  last_used_at: string | null;
  options: AgentOptions;
  created_at: string;
}

export interface InstallerInput {
  name: string;
  server_url: string;
  group_id: number | null;
  token_expires_at: string | null;
  revoked: boolean;
  options: AgentOptions;
}

export interface AgentReleaseManifest {
  version: string;
  product: string;
  agent_exe: string;
  app_exe: string;
  upgrade_code: string;
  /** The MSI recipe; empty: no MSI. */
  wxs: string;
}

export interface InstallersPage {
  profiles: InstallerProfile[];
  release: { id: number; manifest: AgentReleaseManifest; uploaded_at: string; uploaded_by: string } | null;
  /** The server can build MSI files (msitools installed). */
  msi: boolean;
  default_server_url: string;
}
