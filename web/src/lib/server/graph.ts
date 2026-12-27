import 'server-only';
import { ConfidentialClientApplication } from '@azure/msal-node';

/**
 * Microsoft Graph with the app's own identity (client credentials), using an
 * Entra ID provider from Administration > Sign-in. The app registration needs
 * the application permissions User.Read.All and GroupMember.Read.All, with
 * admin consent.
 */
export interface GraphApp {
  tenantId: string;
  clientId: string;
  clientSecret: string;
}

const clients = new Map<string, ConfidentialClientApplication>();

async function accessToken(app: GraphApp): Promise<string> {
  const key = `${app.tenantId}/${app.clientId}/${app.clientSecret}`;
  let cca = clients.get(key);
  if (!cca) {
    cca = new ConfidentialClientApplication({
      auth: { clientId: app.clientId, clientSecret: app.clientSecret, authority: `https://login.microsoftonline.com/${app.tenantId}` },
    });
    clients.set(key, cca);
  }
  // MSAL caches the token until shortly before it expires.
  const result = await cca.acquireTokenByClientCredential({ scopes: ['https://graph.microsoft.com/.default'] });
  if (!result?.accessToken) throw new Error('Graph: no access token');
  return result.accessToken;
}

async function graph<T>(app: GraphApp, url: string, headers: Record<string, string> = {}): Promise<T> {
  const full = url.startsWith('https://') ? url : `https://graph.microsoft.com/v1.0${url}`;
  const res = await fetch(full, {
    headers: { Authorization: `Bearer ${await accessToken(app)}`, ...headers },
    cache: 'no-store',
  });
  if (!res.ok) throw new Error(`Graph ${res.status}: ${(await res.text()).slice(0, 300)}`);
  return (await res.json()) as T;
}

interface Page<T> {
  value: T[];
  '@odata.nextLink'?: string;
}

/**
 * All groups the user is a member of, directly or through nested groups.
 * Both display names and object IDs are returned, so a role can be linked
 * to either (e.g. "GG_Remote_IT").
 */
export async function getUserGroups(app: GraphApp, oid: string): Promise<string[]> {
  const out: string[] = [];
  let url: string | undefined =
    `/users/${encodeURIComponent(oid)}/transitiveMemberOf/microsoft.graph.group?$select=id,displayName&$top=999`;
  while (url) {
    const page: Page<{ id: string; displayName: string | null }> = await graph(app, url);
    for (const g of page.value) {
      out.push(g.id);
      if (g.displayName) out.push(g.displayName);
    }
    url = page['@odata.nextLink'];
  }
  return out;
}
