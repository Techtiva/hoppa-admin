import type { NextConfig } from 'next';

// In production Caddy routes core paths to the Go server before they reach
// Next.js. For `npm run dev`, set HOPPA_BACKEND_URL (e.g. http://localhost:8080)
// and these rewrites proxy the same paths, WebSockets included.
const backend = process.env.HOPPA_BACKEND_URL;
const corePaths = ['/api/core/:path*', '/api/agent/:path*', '/ws/:path*', '/saml/:path*', '/logout', '/healthz'];

const nextConfig: NextConfig = {
  cacheComponents: true,
  partialPrefetching: true,
  output: 'standalone',
  async rewrites() {
    if (!backend) return [];
    return corePaths.map((source) => ({ source, destination: `${backend}${source}` }));
  },
};

export default nextConfig;
