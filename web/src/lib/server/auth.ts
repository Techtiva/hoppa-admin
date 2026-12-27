import 'server-only';
import type { Me } from '@/lib/types';

/** Internal address of the Go core server (not the public URL). */
export const BACKEND_URL = process.env.HOPPA_BACKEND_URL ?? 'http://server:8080';

/**
 * Resolves the signed-in technician for a route handler by asking the Go
 * core server, which owns SAML login and the session table. Returns null
 * when the request has no valid session.
 *
 *   const user = await getUser(request);
 *   if (!user) return Response.json({ error: 'not signed in' }, { status: 401 });
 */
export async function getUser(request: Request): Promise<Me | null> {
  const cookie = request.headers.get('cookie');
  if (!cookie) return null;
  const res = await fetch(`${BACKEND_URL}/api/core/me`, { headers: { cookie }, cache: 'no-store' });
  if (!res.ok) return null;
  return (await res.json()) as Me;
}
