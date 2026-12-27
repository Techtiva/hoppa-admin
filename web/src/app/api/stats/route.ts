import type { RowDataPacket } from 'mysql2';
import { getUser } from '@/lib/server/auth';
import { db } from '@/lib/server/db';

export interface Stats {
  devices: number;
  sessions_24h: number;
  wrong_pins_24h: number;
  technicians_7d: number;
}

// Example of a feature implemented in Next.js: authenticate through the core
// server, then query MariaDB directly.
export async function GET(request: Request) {
  const user = await getUser(request);
  if (!user) return Response.json({ error: 'not signed in' }, { status: 401 });

  const [rows] = await db().query<RowDataPacket[]>(`
    SELECT
      (SELECT COUNT(*) FROM devices) AS devices,
      (SELECT COUNT(*) FROM session_log
         WHERE started_at > UTC_TIMESTAMP() - INTERVAL 1 DAY AND connected_at IS NOT NULL) AS sessions_24h,
      (SELECT COUNT(*) FROM session_log
         WHERE started_at > UTC_TIMESTAMP() - INTERVAL 1 DAY AND status = 'wrong_pin') AS wrong_pins_24h,
      (SELECT COUNT(DISTINCT user_id) FROM session_log
         WHERE started_at > UTC_TIMESTAMP() - INTERVAL 7 DAY AND connected_at IS NOT NULL) AS technicians_7d`);
  const r = rows[0];
  const stats: Stats = {
    devices: Number(r.devices),
    sessions_24h: Number(r.sessions_24h),
    wrong_pins_24h: Number(r.wrong_pins_24h),
    technicians_7d: Number(r.technicians_7d),
  };
  return Response.json(stats);
}
