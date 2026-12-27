import 'server-only';
import type { NextAuthOptions } from 'next-auth';
import type { OAuthConfig } from 'next-auth/providers/oauth';
import AzureADProvider from 'next-auth/providers/azure-ad';
import { BACKEND_URL } from './auth';

/** An OIDC provider as configured in Administration > Sign-in (with its secret). */
export interface OidcProvider {
  id: string;
  type: 'oidc' | 'entra';
  name: string;
  enabled: boolean;
  issuer: string;
  tenant_id: string;
  client_id: string;
  client_secret: string;
  scopes: string;
  groups_claim: string;
  /** The Hoppa account attribute (email or username) matched against match_claim. */
  match_attribute: 'email' | 'username';
  match_claim: string;
}

let cached: { at: number; providers: OidcProvider[] } | null = null;

/** Enabled providers, from the core server (cached for a few seconds). */
export async function oidcProviders(): Promise<OidcProvider[]> {
  if (cached && Date.now() - cached.at < 10_000) return cached.providers;
  const res = await fetch(`${BACKEND_URL}/internal/auth/oidc`, {
    cache: 'no-store',
    headers: { 'X-Internal-Key': process.env.INTERNAL_KEY ?? '' },
  });
  if (!res.ok) throw new Error(`OIDC settings: ${res.status}`);
  cached = { at: Date.now(), providers: (await res.json()) as OidcProvider[] };
  return cached.providers;
}

type Claims = Record<string, unknown> & { sub?: string; oid?: string; email?: string; preferred_username?: string; name?: string };

function groupsFrom(claims: Claims, claim: string): string[] {
  const v = claim ? claims[claim] : undefined;
  if (Array.isArray(v)) return v.filter((g): g is string => typeof g === 'string').slice(0, 500);
  if (typeof v === 'string') return v.split(',').map((g) => g.trim()).filter(Boolean);
  return [];
}

function provider(p: OidcProvider): OAuthConfig<Claims> {
  const scope = p.scopes.trim() || 'openid profile email';
  if (p.type === 'entra') {
    return AzureADProvider({
      id: p.id, name: p.name, clientId: p.client_id, clientSecret: p.client_secret, tenantId: p.tenant_id,
      authorization: { params: { scope, prompt: 'select_account' } },
    }) as unknown as OAuthConfig<Claims>;
  }
  return {
    id: p.id,
    name: p.name,
    type: 'oauth',
    wellKnown: `${p.issuer.replace(/\/$/, '')}/.well-known/openid-configuration`,
    clientId: p.client_id,
    clientSecret: p.client_secret,
    authorization: { params: { scope } },
    idToken: true,
    checks: ['pkce', 'state'],
    profile: (c) => ({ id: String(c.sub), name: c.name ?? c.preferred_username ?? null, email: c.email ?? null }),
  };
}

/**
 * next-auth only runs the OIDC flow. Afterwards /auth/complete hands the
 * identity (and groups) to the Go core server, which owns roles,
 * permissions and the hoppa_session cookie. Built per request, so providers
 * changed in the GUI apply at once.
 */
export async function authOptions(): Promise<NextAuthOptions> {
  const providers = await oidcProviders().catch((e) => {
    console.error('OIDC providers', e);
    return [] as OidcProvider[];
  });
  return {
    providers: providers.map(provider),
    secret: process.env.NEXTAUTH_SECRET,
    session: { strategy: 'jwt', maxAge: 60 * 60 },
    pages: { signIn: '/login', error: '/login' },
    callbacks: {
      async jwt({ token, account, profile }) {
        if (account && profile) {
          const c = profile as Claims;
          const p = providers.find((x) => x.id === account.provider);
          token.provider = account.provider;
          token.subject = p?.type === 'entra' ? c.oid : c.sub;
          token.email = c.email ?? c.preferred_username ?? token.email;
          token.name = c.name ?? token.name;
          token.groups = p?.type === 'entra' ? [] : groupsFrom(c, p?.groups_claim || 'groups');
          const match = c[p?.match_claim || 'email'];
          token.match = typeof match === 'string' ? match : '';
        }
        return token;
      },
    },
  };
}
