import { connection } from 'next/server';
import { brandAsset, getBrand } from '@/lib/server/brand';

/** Serves the brand's logo, organisation logo and favicon; nothing else from the folder. */
export async function GET(_request: Request, { params }: { params: Promise<{ file: string }> }) {
  await connection();
  const { file } = await params;
  const brand = await getBrand();
  const allowed = new Set(['logo.svg', brand.orgLogo, brand.favicon].filter(Boolean));
  const asset = allowed.has(file) ? await brandAsset(file) : null;
  if (!asset) return new Response(null, { status: 404 });
  return new Response(new Uint8Array(asset.body), {
    headers: {
      'Content-Type': asset.type,
      'Cache-Control': 'public, max-age=300',
      // SVG logos are shown as images only; never as a document that could run script.
      'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; sandbox",
      'X-Content-Type-Options': 'nosniff',
    },
  });
}
