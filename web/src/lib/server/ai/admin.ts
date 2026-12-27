import 'server-only';
import { connection } from 'next/server';
import { getUser } from '@/lib/server/auth';
import { serverT } from '@/lib/server/i18n';
import { aiSettings, type AiProvider } from './config';

const types = ['anthropic', 'openai', 'azure', 'ollama', 'compatible'];

export interface ProviderRequest {
  /** The provider as it stands in the form (unsaved); an empty key means the stored one. */
  provider: Omit<AiProvider, 'name'>;
  model?: string;
}

/**
 * Gate for Administration > AI assistant's test buttons: administrators only,
 * whether or not the assistant is switched on (it is tested before that).
 * The X-Requested-With header keeps other sites from triggering provider calls.
 */
export async function aiAdmin(request: Request): Promise<{ provider: Omit<AiProvider, 'name'>; model?: string } | { error: Response }> {
  await connection();
  const t = await serverT();
  if (request.headers.get('x-requested-with') !== 'hoppa') {
    return { error: Response.json({ error: 'missing X-Requested-With header' }, { status: 403 }) };
  }
  const user = await getUser(request);
  if (!user) return { error: Response.json({ error: t('errors.notSignedIn') }, { status: 401 }) };
  if (!user.permissions.admin) return { error: Response.json({ error: t('errors.adminOnly') }, { status: 403 }) };
  const req = (await request.json().catch(() => ({}))) as Partial<ProviderRequest>;
  const p = req.provider;
  if (!p || !types.includes(p.type)) {
    return { error: Response.json({ error: t('aiServer.unknownProvider') }, { status: 400 }) };
  }
  const stored = (await aiSettings()).providers.find((x) => x.id === p.id);
  return {
    provider: {
      id: p.id,
      type: p.type,
      api_key: p.api_key || stored?.api_key,
      base_url: (p.base_url ?? '').trim().replace(/\/+$/, ''),
      resource: (p.resource ?? '').trim(),
      api_version: (p.api_version ?? '').trim(),
    },
    model: typeof req.model === 'string' ? req.model.trim() : undefined,
  };
}

/** The base URL used when the field is empty. */
export function defaultBaseUrl(type: string): string {
  switch (type) {
    case 'anthropic':
      return 'https://api.anthropic.com/v1';
    case 'openai':
      return 'https://api.openai.com/v1';
    case 'ollama':
      return 'http://host.docker.internal:11434/v1';
    default:
      return '';
  }
}
