import { getToken } from 'next-auth/jwt';
import { NextResponse, type NextRequest } from 'next/server';
import { BACKEND_URL } from '@/lib/server/auth';
import { getUserGroups } from '@/lib/server/graph';
import { oidcProviders } from '@/lib/server/oidc';

function to(path: string, request: NextRequest) {
  return NextResponse.redirect(new URL(path, process.env.NEXTAUTH_URL ?? request.url));
}

/**
 * Last step of an OIDC sign-in: collect the groups (Entra ID: from Graph;
 * other providers: from the token claim) and let the Go core server find the
 * account (by the provider's match claim), decide the roles and create the
 * session.
 */
export async function GET(request: NextRequest) {
  const token = await getToken({ req: request, secret: process.env.NEXTAUTH_SECRET });
  if (!token?.provider || !token.subject) return to('/login?error=failed', request);
  const p = (await oidcProviders().catch(() => [])).find((x) => x.id === token.provider);
  if (!p) return to('/login?error=failed', request);

  let groups = token.groups ?? [];
  if (p.type === 'entra') {
    try {
      groups = await getUserGroups({ tenantId: p.tenant_id, clientId: p.client_id, clientSecret: p.client_secret }, token.subject);
    } catch (e) {
      console.error('Graph groups', e);
      return to('/login?error=graph', request);
    }
  }

  const res = await fetch(`${BACKEND_URL}/internal/login`, {
    method: 'POST',
    cache: 'no-store',
    headers: { 'Content-Type': 'application/json', 'X-Internal-Key': process.env.INTERNAL_KEY ?? '' },
    body: JSON.stringify({ provider: p.id, match_value: token.match ?? '', groups }),
  });
  const data = (await res.json().catch(() => ({}))) as { token?: string; max_age?: number; secure?: boolean; error?: string };
  if (!res.ok || !data.token) return to(`/login?error=${encodeURIComponent(data.error ?? 'failed')}`, request);

  const response = to('/', request);
  response.cookies.set('hoppa_session', data.token, {
    httpOnly: true,
    secure: data.secure ?? false,
    sameSite: 'lax',
    path: '/',
    maxAge: data.max_age,
  });
  return response;
}
