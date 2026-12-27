import { aiUser, validChatId } from '@/lib/server/ai/access';
import { maxHistoryMessages } from '@/lib/server/ai/config';
import { deleteConversation, loadMessages, ownsConversation } from '@/lib/server/ai/store';
import { serverT } from '@/lib/server/i18n';

const notFound = async () => Response.json({ error: (await serverT())('aiServer.notFound') }, { status: 404 });

type Params = { params: Promise<{ id: string }> };

export async function GET(request: Request, { params }: Params) {
  const auth = await aiUser(request);
  if ('error' in auth) return auth.error;
  const { id } = await params;
  if (!validChatId(id) || !(await ownsConversation(id, auth.user.id))) return notFound();
  return Response.json(await loadMessages(id, auth.user.id, maxHistoryMessages));
}

export async function DELETE(request: Request, { params }: Params) {
  const auth = await aiUser(request);
  if ('error' in auth) return auth.error;
  const { id } = await params;
  if (!validChatId(id) || !(await deleteConversation(id, auth.user.id))) return notFound();
  return new Response(null, { status: 204 });
}
