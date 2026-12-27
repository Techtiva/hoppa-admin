import 'server-only';
import { readdir, readFile } from 'node:fs/promises';
import path from 'node:path';
import { cookies, headers } from 'next/headers';
import { LANG_COOKIE, languageCode, mergeMessages, type LanguageInfo, type Messages } from '@/lib/i18n';
import en from '@/locales/en.json';
import sv from '@/locales/sv.json';
import { BRAND_DIR, DEFAULT_BRAND_DIR, getBrand } from './brand';

interface Pack {
  meta: LanguageInfo;
  web: Messages;
}

const builtin: Record<string, Messages> = { en: en as Messages, sv: sv as Messages };

function meta(code: string, m: Messages | undefined): LanguageInfo {
  const name = typeof m?._meta === 'object' ? (m._meta as Messages).name : undefined;
  const locale = typeof m?._meta === 'object' ? (m._meta as Messages).locale : undefined;
  return { code, name: typeof name === 'string' ? name : code, locale: typeof locale === 'string' ? locale : code };
}

/** Language packs from the brand folder: locales/<code>.json with a "web" section. */
async function loadBrandPacks(): Promise<Record<string, Pack>> {
  const out: Record<string, Pack> = {};
  if (BRAND_DIR === DEFAULT_BRAND_DIR) return out;
  const dir = path.join(BRAND_DIR, 'locales');
  let files: string[] = [];
  try {
    files = await readdir(dir);
  } catch {
    return out;
  }
  for (const f of files) {
    const code = f.replace(/\.json$/, '');
    if (!f.endsWith('.json') || !languageCode.test(code)) continue;
    try {
      const pack = JSON.parse(await readFile(path.join(dir, f), 'utf8')) as Messages;
      out[code] = { meta: meta(code, pack), web: (pack.web as Messages) ?? {} };
    } catch (e) {
      console.error(`i18n: ${path.join(dir, f)} is not valid JSON, ignored:`, e);
    }
  }
  return out;
}

let packs: Promise<Record<string, Pack>> | null = null;
const brandPacks = () => (packs ??= loadBrandPacks());

/** Every language offered: the built-in ones plus those the brand adds. */
export async function languages(): Promise<LanguageInfo[]> {
  const extra = await brandPacks();
  const codes = [...new Set([...Object.keys(builtin), ...Object.keys(extra)])];
  // Built-in languages keep their own name and locale; a brand pack only names languages it adds.
  return codes.map((c) => (builtin[c] ? meta(c, builtin[c]) : extra[c].meta)).sort((a, b) => a.name.localeCompare(b.name));
}

/**
 * All texts for a language: English underneath (so a missing key shows
 * English, never a key), then the language, then the brand's changes.
 */
export async function messages(code: string): Promise<Messages> {
  const extra = await brandPacks();
  return mergeMessages(builtin.en, extra.en?.web, code === 'en' ? undefined : builtin[code], code === 'en' ? undefined : extra[code]?.web);
}

/** The language for this request: the user's cookie, the brand's default, the browser, English. */
export async function currentLanguage(): Promise<LanguageInfo> {
  const available = await languages();
  const find = (code: string | undefined) => available.find((l) => l.code === code);
  const fromCookie = find((await cookies()).get(LANG_COOKIE)?.value);
  if (fromCookie) return fromCookie;
  const fromBrand = find((await getBrand()).defaultLanguage);
  if (fromBrand) return fromBrand;
  for (const part of ((await headers()).get('accept-language') ?? '').split(',')) {
    const tag = part.split(';')[0].trim();
    const hit = find(tag) ?? find(tag.slice(0, 2));
    if (hit) return hit;
  }
  return find('en')!;
}

/** Translator for route handlers and server components ({{name}} placeholders, as in i18next). */
export async function serverT(): Promise<(key: string, vars?: Record<string, string | number>) => string> {
  const msgs = await messages((await currentLanguage()).code);
  return (key, vars) => {
    let v: string | Messages | undefined = msgs;
    for (const part of key.split('.')) v = typeof v === 'object' ? v[part] : undefined;
    const s = typeof v === 'string' ? v : key;
    return s.replace(/\{\{(\w+)\}\}/g, (_, k: string) => String(vars?.[k] ?? ''));
  };
}
