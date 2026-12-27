import 'server-only';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { z } from 'zod';
import type { Brand } from '@/lib/brand';

/** Shipped with the image; used for everything the custom brand leaves out. */
export const DEFAULT_BRAND_DIR = path.join(process.cwd(), 'brand', 'default');
/** The organisation's brand folder (mounted read-only in Docker). */
export const BRAND_DIR = process.env.BRAND_DIR || DEFAULT_BRAND_DIR;

const color = z.string().regex(/^#[0-9a-fA-F]{6}$/);
const fileName = z.string().regex(/^[A-Za-z0-9._-]+\.(svg|png|ico)$/);

const brandSchema = z.object({
  name: z.string().min(1).max(40),
  nameAccent: z.string().max(40),
  tagline: z.string().max(60),
  appName: z.string().max(60),
  organization: z.string().max(120),
  colors: z.object({
    primary: color, primaryDark: color, secondary: color, secondaryLight: color,
    warning: color, warningLight: color, divider: color,
  }),
  orgLogo: fileName.nullable(),
  favicon: fileName.nullable(),
  defaultLanguage: z.string().regex(/^[a-z]{2}(-[A-Z]{2})?$/),
});

async function readJson(dir: string): Promise<unknown> {
  return JSON.parse(await readFile(path.join(dir, 'brand.json'), 'utf8'));
}

let cached: Promise<Brand> | null = null;

async function load(): Promise<Brand> {
  const base = brandSchema.parse(await readJson(DEFAULT_BRAND_DIR));
  if (BRAND_DIR === DEFAULT_BRAND_DIR) return base;
  try {
    const custom = (await readJson(BRAND_DIR)) as Partial<Brand>;
    // Missing fields and colours fall back to the default brand.
    return brandSchema.parse({ ...base, ...custom, colors: { ...base.colors, ...custom.colors } });
  } catch (e) {
    console.error(`brand: ${BRAND_DIR}/brand.json is invalid, using the default brand:`, e);
    return base;
  }
}

/** The active brand. Read once per process: change the folder, then restart the container. */
export function getBrand(): Promise<Brand> {
  cached ??= load();
  return cached;
}

const types: Record<string, string> = { svg: 'image/svg+xml', png: 'image/png', ico: 'image/x-icon' };

/** A logo or icon from the brand folder (falling back to the default brand), or null. */
export async function brandAsset(name: string): Promise<{ body: Buffer; type: string } | null> {
  if (!fileName.safeParse(name).success) return null;
  for (const dir of BRAND_DIR === DEFAULT_BRAND_DIR ? [DEFAULT_BRAND_DIR] : [BRAND_DIR, DEFAULT_BRAND_DIR]) {
    try {
      return { body: await readFile(path.join(dir, name)), type: types[name.split('.').pop()!] };
    } catch {
      // Not in this folder; try the next one.
    }
  }
  return null;
}
