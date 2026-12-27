import 'server-only';
import { connection } from 'next/server';
import { getUser } from '@/lib/server/auth';
import { serverT } from '@/lib/server/i18n';
import type { Me } from '@/lib/types';
import { aiEnabled } from './config';

/**
 * Gate for every /api/ai route: 404 while the feature is off (it does not
 * exist), 401 without a session, 403 without the role permission. The switch
 * is in Administration > AI assistant; the core server reports
 * permissions.use_ai only while it is on.
 */
export async function aiUser(request: Request): Promise<{ user: Me } | { error: Response }> {
  // Per request, never at build time: the switch and the user decide the answer.
  await connection();
  if (!(await aiEnabled())) return { error: new Response(null, { status: 404 }) };
  const user = await getUser(request);
  const t = await serverT();
  if (!user) return { error: Response.json({ error: t('errors.notSignedIn') }, { status: 401 }) };
  if (!user.permissions.use_ai) {
    return { error: Response.json({ error: t('aiServer.noPermission') }, { status: 403 }) };
  }
  return { user };
}

/** Chat IDs are created by the browser (useChat); accept only plain tokens. */
export const validChatId = (id: unknown): id is string => typeof id === 'string' && /^[A-Za-z0-9_-]{8,32}$/.test(id);
