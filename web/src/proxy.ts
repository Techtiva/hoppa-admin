import { NextResponse, type NextRequest } from 'next/server';

// Optimistic check only: the core server validates the session on every API
// call and the console redirects to /login on a 401.
export function proxy(request: NextRequest) {
  if (!request.cookies.has('hoppa_session')) {
    return NextResponse.redirect(new URL('/login', request.url));
  }
}

export const config = {
  // Skips the sign-in flow (/login, /auth/complete, /api/auth), paths served
  // by the Go core server, API routes and static files (anything with a dot,
  // e.g. /brand/logo.svg).
  matcher: ['/((?!_next/|api/|auth/|ws/|saml/|login|logout|healthz|signed-out|.*\\..*).*)'],
};
