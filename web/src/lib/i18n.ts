/**
 * Translations (docs/translations.md). Built-in languages are
 * src/locales/<code>.json; a brand can add languages or change any text with
 * <BRAND_DIR>/locales/<code>.json (its "web" section). Keys are nested by area
 * and looked up with dotted paths, e.g. "addressBook.title".
 */

/** Cookie holding the user's language; mirrored in their profile settings. */
export const LANG_COOKIE = 'hoppa_lang';

export interface LanguageInfo {
  /** e.g. "en", "sv", "fi" */
  code: string;
  /** Name in the language itself, e.g. "Svenska" */
  name: string;
  /** BCP 47 tag for dates and numbers, e.g. "sv-SE" */
  locale: string;
}

export type Messages = { [key: string]: string | Messages };

export const languageCode = /^[a-z]{2}(-[A-Z]{2})?$/;

/** Deep merge for message trees; later sources win, plain strings only. */
export function mergeMessages(...sources: (Messages | undefined)[]): Messages {
  const out: Messages = {};
  for (const src of sources) {
    if (!src) continue;
    for (const [k, v] of Object.entries(src)) {
      if (typeof v === 'string') out[k] = v;
      else if (v && typeof v === 'object') out[k] = mergeMessages(typeof out[k] === 'object' ? (out[k] as Messages) : undefined, v);
    }
  }
  return out;
}

/** Sets the language cookie for a year; the page then needs a reload. */
export function storeLanguage(code: string) {
  document.cookie = `${LANG_COOKIE}=${encodeURIComponent(code)}; path=/; max-age=31536000; samesite=lax`;
}
