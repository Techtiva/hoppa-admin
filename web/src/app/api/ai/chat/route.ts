import {
  convertToModelMessages, createIdGenerator, createUIMessageStreamResponse, streamText, toUIMessageStream, type UIMessage,
} from 'ai';
import { aiUser, validChatId } from '@/lib/server/ai/access';
import { aiLimits, aiScreenshotsEnabled, resolveModel } from '@/lib/server/ai/config';
import { systemPrompt } from '@/lib/server/ai/prompt';
import { getBrand } from '@/lib/server/brand';
import { currentLanguage, languages, serverT } from '@/lib/server/i18n';
import {
  createConversation, deviceForSession, loadMessages, ownsConversation, questionsLastHour, saveMessages,
} from '@/lib/server/ai/store';

interface ChatRequest {
  id?: unknown;
  message?: UIMessage;
  model?: unknown;
  sessionId?: unknown;
  language?: unknown;
}

const json = (error: string, status: number) => Response.json({ error }, { status });

// Only the answer text is kept and sent back. Claude's reasoning blocks are
// signed against the exact conversation it saw; since stored questions differ
// from what was sent (screenshots are replaced by a note), sending them back
// makes Claude reject the whole request. Earlier reasoning is not needed anyway.
const answerText = (m: UIMessage): UIMessage =>
  m.role === 'assistant' ? { ...m, parts: m.parts.filter((p) => p.type === 'text') } : m;

const imageUrl = /^data:image\/(jpeg|png);base64,[A-Za-z0-9+/=]+$/;

/**
 * One question to the assistant. The browser sends only the new message; the
 * earlier ones are read from the database, so the conversation the model sees
 * is the one that was stored.
 */
export async function POST(request: Request) {
  const auth = await aiUser(request);
  if ('error' in auth) return auth.error;
  const { user } = auth;
  const t = await serverT();

  const body = (await request.json().catch(() => ({}))) as ChatRequest;
  if (!validChatId(body.id)) return json(t('aiServer.invalidChat'), 400);
  const modelId = typeof body.model === 'string' ? body.model : '';
  const model = await resolveModel(modelId);
  const limits = await aiLimits();
  if (!model) return json(t('aiServer.modelNotAllowed'), 400);

  const parts = body.message?.parts ?? [];
  const images = parts.filter((p) => p.type === 'file');
  // Only a single screenshot from the viewer, and only with both switches and the role permission.
  if (images.length) {
    if (!(await aiScreenshotsEnabled()) || !user.permissions.ai_screenshot) return json(t('aiServer.noScreenshots'), 403);
    const img = images[0];
    if (images.length > 1 || !imageUrl.test(img.url) || img.url.length > limits.maxImageChars) {
      return json(t('aiServer.invalidScreenshot'), 400);
    }
  }
  let text = parts.map((p) => (p.type === 'text' ? p.text : '')).join('').trim();
  if (!text && images.length) text = t('aiServer.defaultScreenshotQuestion');
  if (body.message?.role !== 'user' || !text) return json(t('aiServer.empty'), 400);
  if (text.length > limits.maxMessageChars) return json(t('aiServer.tooLong', { max: limits.maxMessageChars }), 400);
  if (await questionsLastHour(user.id) >= limits.requestsPerHour) {
    return json(t('aiServer.rateLimited'), 429);
  }

  const sessionId = typeof body.sessionId === 'string' && /^[0-9a-f]{32}$/.test(body.sessionId) ? body.sessionId : null;
  const device = sessionId ? await deviceForSession(sessionId, user.id) : null;

  const chatId = body.id;
  const exists = await ownsConversation(chatId, user.id);
  const previous = exists ? (await loadMessages(chatId, user.id, limits.maxHistoryMessages)).map(answerText) : [];
  const questionId = typeof body.message.id === 'string' ? body.message.id.slice(0, 64) : crypto.randomUUID();
  // What is stored: the text, and only a note that a screenshot was sent.
  const question: UIMessage = {
    id: questionId,
    role: 'user',
    parts: [{ type: 'text', text: images.length ? `${t('aiServer.screenshotNote')}\n${text}` : text }],
  };
  // What the model gets: the image as well.
  const sent: UIMessage = images.length
    ? { id: questionId, role: 'user', parts: [{ type: 'file', mediaType: images[0].mediaType, url: images[0].url }, { type: 'text', text }] }
    : question;
  if (!exists && !(await createConversation(user.id, chatId, {
    sessionId, deviceId: device?.id ?? null, model: modelId, title: text.replace(/\s+/g, ' ').slice(0, 80),
  }))) {
    return json(t('aiServer.invalidChat'), 409);
  }
  const messages = [...previous, question];
  // Answer in the language the technician uses the console in.
  const answerLanguage = (await languages()).find((l) => l.code === body.language) ?? (await currentLanguage());

  const result = streamText({
    model,
    system: systemPrompt(device, (await getBrand()).organization, answerLanguage.name),
    messages: await convertToModelMessages([...previous, sent]),
    maxOutputTokens: limits.maxOutputTokens,
    abortSignal: request.signal,
  });

  return createUIMessageStreamResponse({
    stream: toUIMessageStream({
      stream: result.stream,
      originalMessages: messages,
      generateMessageId: createIdGenerator({ prefix: 'msg', size: 16 }),
      onError: (error) => {
        console.error('ai chat:', error);
        return t('aiServer.unavailable');
      },
      onEnd: async ({ responseMessage, isAborted }) => {
        let usage: { inputTokens?: number; outputTokens?: number } = {};
        try {
          usage = await result.totalUsage;
        } catch {
          // Aborted or failed generations may have no usage figures.
        }
        const answered = responseMessage.parts.some((p) => p.type === 'text' && p.text.trim());
        await saveMessages(chatId, [
          { message: question, inputTokens: usage.inputTokens },
          ...(answered ? [{ message: answerText(responseMessage), outputTokens: usage.outputTokens }] : []),
        ]).catch((e) => console.error('ai chat: save', e));
        if (isAborted) console.info(`ai chat: user ${user.id} stopped an answer`);
        if (images.length) console.info(`ai chat: user ${user.id} sent a screenshot${sessionId ? ` in session ${sessionId}` : ''}`);
      },
    }),
  });
}
