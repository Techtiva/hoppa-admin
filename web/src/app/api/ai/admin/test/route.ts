import { generateText } from 'ai';
import { aiAdmin } from '@/lib/server/ai/admin';
import { providerModel } from '@/lib/server/ai/config';

/** Sends a one-word question to a model, to check the key, the URL and the model name. */
export async function POST(request: Request) {
  const auth = await aiAdmin(request);
  if ('error' in auth) return auth.error;
  const model = auth.model ? providerModel(auth.provider, auth.model) : null;
  if (!model) return Response.json({ ok: false, error: 'model missing' }, { status: 400 });
  const started = Date.now();
  try {
    const r = await generateText({
      model,
      prompt: 'Reply with the single word OK.',
      maxOutputTokens: 20,
      maxRetries: 0,
      abortSignal: AbortSignal.timeout(30_000),
    });
    return Response.json({ ok: true, reply: r.text.trim().slice(0, 100), ms: Date.now() - started });
  } catch (e) {
    return Response.json({ ok: false, error: (e as Error).message.slice(0, 500), ms: Date.now() - started });
  }
}
