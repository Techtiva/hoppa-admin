import { aiAdmin, defaultBaseUrl } from '@/lib/server/ai/admin';

type Listed = { id?: string; display_name?: string };

/**
 * Lists the models a provider offers with the given (or stored) key, for the
 * model picker. Azure has no such list for an API key: there the model is
 * the deployment name, typed by hand.
 */
export async function POST(request: Request) {
  const auth = await aiAdmin(request);
  if ('error' in auth) return auth.error;
  const p = auth.provider;
  if (p.type === 'azure') return Response.json({ ok: false, error: 'Azure: enter the deployment name' });
  const base = p.base_url || defaultBaseUrl(p.type);
  const key = p.api_key ?? '';
  const url = p.type === 'anthropic' ? `${base}/models?limit=1000` : `${base}/models`;
  const headers: Record<string, string> = p.type === 'anthropic'
    ? { 'x-api-key': key, 'anthropic-version': '2023-06-01' }
    : key ? { Authorization: `Bearer ${key}` } : {};
  try {
    const res = await fetch(url, { headers, cache: 'no-store', signal: AbortSignal.timeout(15_000) });
    const body = (await res.json().catch(() => ({}))) as { data?: Listed[]; error?: { message?: string } | string };
    if (!res.ok) {
      const msg = typeof body.error === 'string' ? body.error : body.error?.message;
      return Response.json({ ok: false, error: `${res.status} ${msg ?? res.statusText}`.slice(0, 500) });
    }
    const models = (body.data ?? [])
      .filter((m): m is Listed & { id: string } => typeof m.id === 'string')
      .map((m) => ({ model: m.id, label: m.display_name || m.id }))
      .sort((a, b) => a.model.localeCompare(b.model));
    return Response.json({ ok: true, models });
  } catch (e) {
    return Response.json({ ok: false, error: (e as Error).message.slice(0, 500) });
  }
}
