import 'server-only';
import type { ResultSetHeader, RowDataPacket } from 'mysql2';
import type { UIMessage } from 'ai';
import { db } from '@/lib/server/db';
import type { DeviceContext } from './prompt';

// Tables ai_conversations / ai_messages are created by the Go core server
// (server/core/db.go), which also deletes them after AI_RETENTION_DAYS.
// Every query is scoped to the signed-in user.

export interface ConversationSummary {
  id: string;
  title: string;
  model: string;
  device_id: string | null;
  updated_at: string;
}

/** Returns false when the ID is already taken (by another user's conversation). */
export async function createConversation(
  userId: number,
  id: string,
  c: { sessionId: string | null; deviceId: string | null; model: string; title: string },
): Promise<boolean> {
  try {
    await db().query(
      `INSERT INTO ai_conversations (id, user_id, session_id, device_id, title, model, created_at, updated_at)
       VALUES (?,?,?,?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
      [id, userId, c.sessionId, c.deviceId, c.title.slice(0, 200), c.model.slice(0, 100)],
    );
    return true;
  } catch (e) {
    if ((e as { code?: string }).code === 'ER_DUP_ENTRY') return false;
    throw e;
  }
}

export async function ownsConversation(id: string, userId: number): Promise<boolean> {
  const [rows] = await db().query<RowDataPacket[]>(
    'SELECT 1 FROM ai_conversations WHERE id=? AND user_id=?', [id, userId]);
  return rows.length > 0;
}

export async function loadMessages(id: string, userId: number, limit: number): Promise<UIMessage[]> {
  const [rows] = await db().query<RowDataPacket[]>(
    `SELECT m.content FROM ai_messages m JOIN ai_conversations c ON c.id = m.conversation_id
     WHERE c.id=? AND c.user_id=? ORDER BY m.id DESC LIMIT ?`, [id, userId, limit]);
  return rows.reverse().flatMap((r) => {
    try {
      return [JSON.parse(r.content as string) as UIMessage];
    } catch {
      return [];
    }
  });
}

export async function saveMessages(
  id: string,
  messages: { message: UIMessage; inputTokens?: number; outputTokens?: number }[],
): Promise<void> {
  for (const m of messages) {
    await db().query(
      `INSERT INTO ai_messages (conversation_id, role, content, input_tokens, output_tokens, created_at)
       VALUES (?,?,?,?,?,UTC_TIMESTAMP())`,
      [id, m.message.role, JSON.stringify(m.message), m.inputTokens ?? 0, m.outputTokens ?? 0],
    );
  }
  await db().query('UPDATE ai_conversations SET updated_at=UTC_TIMESTAMP() WHERE id=?', [id]);
}

export async function listConversations(userId: number, limit = 20): Promise<ConversationSummary[]> {
  const [rows] = await db().query<RowDataPacket[]>(
    `SELECT id, title, model, device_id, updated_at FROM ai_conversations
     WHERE user_id=? ORDER BY updated_at DESC LIMIT ?`, [userId, limit]);
  return rows.map((r) => ({
    id: r.id, title: r.title, model: r.model, device_id: r.device_id,
    updated_at: new Date(r.updated_at).toISOString(),
  }));
}

export async function deleteConversation(id: string, userId: number): Promise<boolean> {
  const [res] = await db().query<ResultSetHeader>(
    'DELETE FROM ai_conversations WHERE id=? AND user_id=?', [id, userId]);
  return res.affectedRows > 0;
}

/** Questions the user asked in the last hour, across all servers (shared database). */
export async function questionsLastHour(userId: number): Promise<number> {
  const [rows] = await db().query<RowDataPacket[]>(
    `SELECT COUNT(*) AS n FROM ai_messages m JOIN ai_conversations c ON c.id = m.conversation_id
     WHERE c.user_id=? AND m.role='user' AND m.created_at > UTC_TIMESTAMP() - INTERVAL 1 HOUR`, [userId]);
  return Number(rows[0]?.n ?? 0);
}

/** OS and agent version of the device in one of the user's own remote sessions. */
export async function deviceForSession(sid: string, userId: number): Promise<(DeviceContext & { id: string }) | null> {
  const [rows] = await db().query<RowDataPacket[]>(
    `SELECT d.id, d.os, d.agent_version FROM session_log l JOIN devices d ON d.id = l.device_id
     WHERE l.id=? AND l.user_id=?`, [sid, userId]);
  const r = rows[0];
  return r ? { id: r.id, os: r.os, version: r.agent_version } : null;
}
