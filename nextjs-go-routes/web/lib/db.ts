// Must do the same work as ../internal/db/db.go.
import { Pool } from "pg";

const MAX_CONNECTIONS = 10;

// Next.js can load this file once per route, but all routes must share one pool.
const shared = globalThis as { pool?: Pool };

export function pool(): Pool {
  return (shared.pool ??= new Pool({
    connectionString: process.env.DATABASE_URL,
    max: MAX_CONNECTIONS,
  }));
}
