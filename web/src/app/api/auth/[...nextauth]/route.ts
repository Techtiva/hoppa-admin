import NextAuth from 'next-auth';
import type { NextRequest } from 'next/server';
import { authOptions } from '@/lib/server/oidc';

type Ctx = { params: Promise<{ nextauth: string[] }> };

// Options are built per request: providers come from Administration > Sign-in.
async function handler(req: NextRequest, ctx: Ctx) {
  return NextAuth(req, { params: await ctx.params }, await authOptions());
}

export { handler as GET, handler as POST };
