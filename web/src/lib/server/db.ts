import 'server-only';
import mysql from 'mysql2/promise';

const globalForDb = globalThis as unknown as { hoppaPool?: mysql.Pool };

/**
 * Shared MariaDB pool for Next.js route handlers. The schema is owned and
 * migrated by the Go core server (server/core/db.go); add new tables there
 * so both sides agree on them.
 */
export function db(): mysql.Pool {
  globalForDb.hoppaPool ??= mysql.createPool({
    host: process.env.DB_HOST ?? 'mariadb',
    port: Number(process.env.DB_PORT ?? 3306),
    user: process.env.DB_USER ?? 'hoppa',
    password: process.env.DB_PASSWORD ?? '',
    database: process.env.DB_NAME ?? 'hoppa',
    connectionLimit: 5,
    timezone: 'Z',
  });
  return globalForDb.hoppaPool;
}
