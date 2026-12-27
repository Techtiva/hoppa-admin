import { aiUser } from '@/lib/server/ai/access';
import { listConversations } from '@/lib/server/ai/store';

export async function GET(request: Request) {
  const auth = await aiUser(request);
  if ('error' in auth) return auth.error;
  return Response.json(await listConversations(auth.user.id));
}
