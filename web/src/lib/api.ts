import type {
  AccountInput, AgentReleaseManifest, AgentSecurity, InstallerInput, InstallersPage, AiModelList, AiProviderTest, AiTestResult, AuthSettings, AuthSettingsPage, Device, DevicePage, LdapSyncPreview, LdapSyncStatus,
  Group, LdapSettings, LdapTestResult, LoginMethods, Me, Notice, Prefs, Role, SamlSettings, SamlTestResult, SessionLogPage,
  SystemSettings, UserRow,
} from './types';

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

/**
 * Browser-side fetch for the Go core API (/api/core/*) and our own Next.js
 * route handlers (/api/*). The X-Requested-With header is the core API's
 * CSRF protection for state-changing requests.
 */
// Set once by I18nProvider: the language the servers should answer in, and
// a translator for the few messages produced here.
let language = 'en';
let translate = (key: string, vars?: Record<string, string | number>) => key + (vars ? ` ${JSON.stringify(vars)}` : '');

export function configureApi(lang: string, t: typeof translate) {
  language = lang;
  translate = t;
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    cache: 'no-store',
    headers: {
      'X-Requested-With': 'hoppa',
      'Accept-Language': language,
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  // A 401 from a sign-in form is a wrong password, not an ended session.
  if (res.status === 401 && !path.startsWith('/api/core/auth/')) {
    // /login is served by the Go core server (SAML), not by a Next.js page.
    // eslint-disable-next-line @next/next/no-location-assign-relative-destination
    window.location.href = '/login';
    throw new ApiError(translate('errors.notSignedIn'), 401);
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(data.error || translate('errors.requestFailed', { status: res.status }), res.status);
  return data as T;
}

export const core = {
  me: () => api<Me>('GET', '/api/core/me'),
  authMethods: () => api<LoginMethods>('GET', '/api/core/auth/methods'),
  passwordLogin: (username: string, password: string) =>
    api<{ setup: boolean }>('POST', '/api/core/auth/password', { username, password }),
  ldapLogin: (username: string, password: string) => api<{ setup: boolean }>('POST', '/api/core/auth/ldap', { username, password }),
  setup: (u: { username: string; name: string; email: string; password: string }) => api<void>('POST', '/api/core/setup', u),
  changePassword: (current: string, next: string) => api<void>('POST', '/api/core/me/password', { current, new: next }),
  systemSettings: () => api<SystemSettings>('GET', '/api/core/admin/system'),
  agentSecurity: () => api<AgentSecurity>('GET', '/api/core/admin/agent-security'),
  revealEnrollKey: () => api<{ key: string; source: string }>('GET', '/api/core/admin/enroll-key'),
  installers: () => api<InstallersPage>('GET', '/api/core/admin/installers'),
  saveInstaller: (id: number | null, p: InstallerInput) =>
    id ? api<{ id: number }>('PUT', `/api/core/admin/installers/${id}`, p) : api<{ id: number }>('POST', '/api/core/admin/installers', p),
  deleteInstaller: (id: number) => api<void>('DELETE', `/api/core/admin/installers/${id}`),
  newInstallerToken: (id: number) => api<void>('POST', `/api/core/admin/installers/${id}/token`),
  uploadAgentRelease: async (file: File) => {
    const res = await fetch('/api/core/admin/agent-release', {
      method: 'POST', credentials: 'same-origin', body: file,
      headers: { 'X-Requested-With': 'hoppa', 'Accept-Language': language, 'Content-Type': 'application/zip' },
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError(data.error || translate('errors.requestFailed', { status: res.status }), res.status);
    return data as AgentReleaseManifest;
  },
  revokeDeviceCert: (id: string) => api<void>('POST', `/api/core/devices/${id}/revoke-cert`),
  saveSystemSettings: (s: SystemSettings) => api<SystemSettings>('PUT', '/api/core/admin/system', s),
  testAiModel: (req: AiProviderTest) => api<AiTestResult>('POST', '/api/ai/admin/test', req),
  listAiModels: (req: AiProviderTest) => api<AiModelList>('POST', '/api/ai/admin/models', req),
  authSettings: () => api<AuthSettingsPage>('GET', '/api/core/admin/auth'),
  saveAuthSettings: (s: AuthSettings) => api<AuthSettings>('PUT', '/api/core/admin/auth', s),
  testLdap: (ldap: LdapSettings, username = '', password = '') =>
    api<LdapTestResult>('POST', '/api/core/admin/auth/ldap/test', { ldap, username, password }),
  testSaml: (saml: SamlSettings) => api<SamlTestResult>('POST', '/api/core/admin/auth/saml/test', saml),
  previewLdapSync: (ldap: LdapSettings) => api<LdapSyncPreview>('POST', '/api/core/admin/auth/ldap/sync/preview', { ldap }),
  runLdapSync: () => api<LdapSyncStatus>('POST', '/api/core/admin/auth/ldap/sync'),
  resetPassword: (id: number, password: string) => api<void>('PUT', `/api/core/admin/users/${id}/password`, { password }),
  devices: () => api<Device[]>('GET', '/api/core/devices'),
  /** Filtered, sorted and paged on the server; group is '', 'none' or a group ID. */
  devicePage: (q: { q?: string; group?: string; online?: boolean; favorites?: boolean; page: number; perPage: number }) => {
    const p = new URLSearchParams({ limit: String(q.perPage), offset: String(q.page * q.perPage) });
    if (q.q) p.set('q', q.q);
    if (q.group) p.set('group', q.group);
    if (q.online) p.set('online', '1');
    if (q.favorites) p.set('favorites', '1');
    return api<DevicePage>('GET', `/api/core/devices?${p}`);
  },
  updateDevice: (id: string, d: { alias: string; notes: string }) => api<void>('PATCH', `/api/core/devices/${id}`, d),
  setDeviceGroup: (id: string, groupId: number | null) =>
    api<void>('PUT', `/api/core/devices/${id}/group`, { group_id: groupId }),
  deleteDevice: (id: string) => api<void>('DELETE', `/api/core/devices/${id}`),
  groups: () => api<Group[]>('GET', '/api/core/groups'),
  createGroup: (name: string) => api<{ id: number }>('POST', '/api/core/groups', { name }),
  renameGroup: (id: number, name: string) => api<void>('PATCH', `/api/core/groups/${id}`, { name }),
  deleteGroup: (id: number) => api<void>('DELETE', `/api/core/groups/${id}`),
  connect: (deviceId: string, pin: string) =>
    api<{ sid: string }>('POST', '/api/core/connect', { device_id: deviceId, pin }),
  sessions: (q: { mine: boolean; statuses: string[]; page: number; perPage: number }) => {
    const p = new URLSearchParams({ limit: String(q.perPage), offset: String(q.page * q.perPage) });
    if (q.mine) p.set('mine', '1');
    if (q.statuses.length) p.set('status', q.statuses.join(','));
    return api<SessionLogPage>('GET', `/api/core/sessions?${p}`);
  },
  prefs: () => api<Prefs>('GET', '/api/core/me/prefs'),
  savePrefs: (p: Prefs) => api<Prefs>('PUT', '/api/core/me/prefs', p),
  setFavorite: (id: string, on: boolean) => api<void>(on ? 'PUT' : 'DELETE', `/api/core/me/favorites/${id}`),
  revealPin: (id: string) => api<{ pin: string }>('POST', `/api/core/devices/${id}/pin`),
  users: () => api<UserRow[]>('GET', '/api/core/users'),
  roles: () => api<Role[]>('GET', '/api/core/admin/roles'),
  saveRole: (r: Partial<Role> & { name: string }) =>
    r.id ? api<{ id: number }>('PUT', `/api/core/admin/roles/${r.id}`, r) : api<{ id: number }>('POST', '/api/core/admin/roles', r),
  deleteRole: (id: number) => api<void>('DELETE', `/api/core/admin/roles/${id}`),
  createUser: (u: AccountInput) => api<{ id: number }>('POST', '/api/core/admin/users', u),
  updateUser: (id: number, u: AccountInput) => api<void>('PUT', `/api/core/admin/users/${id}`, u),
  deleteUser: (id: number) => api<void>('DELETE', `/api/core/admin/users/${id}`),
  notices: () => api<Notice[]>('GET', '/api/core/notices'),
  sendNotice: (n: { body: string; all_clients: boolean; groups: number[]; hours: number }) =>
    api<{ id: number; sent: number }>('POST', '/api/core/notices', n),
  revokeNotice: (id: number) => api<void>('POST', `/api/core/notices/${id}/revoke`),
};
