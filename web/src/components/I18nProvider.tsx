'use client';
import { createInstance } from 'i18next';
import { createContext, useContext, useMemo, useState, type ReactNode } from 'react';
import { I18nextProvider, initReactI18next, useTranslation } from 'react-i18next';
import { configureApi } from '@/lib/api';
import type { LanguageInfo, Messages } from '@/lib/i18n';

const LanguageContext = createContext<{ current: LanguageInfo; available: LanguageInfo[] } | null>(null);

/** Starts i18next with the texts the server already resolved, so the first paint is translated. */
export function I18nProvider({ language, languages, messages, children }: {
  language: LanguageInfo;
  languages: LanguageInfo[];
  messages: Messages;
  children: ReactNode;
}) {
  const [i18n] = useState(() => {
    const inst = createInstance();
    void inst.use(initReactI18next).init({
      lng: language.code,
      resources: { [language.code]: { translation: messages } },
      initAsync: false,
      interpolation: { escapeValue: false }, // React escapes already
    });
    configureApi(language.code, (key, vars) => inst.t(key, vars));
    return inst;
  });
  const value = useMemo(() => ({ current: language, available: languages }), [language, languages]);
  return (
    <I18nextProvider i18n={i18n}>
      <LanguageContext.Provider value={value}>{children}</LanguageContext.Provider>
    </I18nextProvider>
  );
}

export function useLanguage() {
  const v = useContext(LanguageContext);
  if (!v) throw new Error('useLanguage outside I18nProvider');
  return v;
}

/** Dates, durations and sizes in the active language. */
export function useFormat() {
  const { t } = useTranslation();
  const { locale } = useLanguage().current;
  return useMemo(() => {
    const dateTime = (iso: string | number) => new Date(iso).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'medium' });
    return {
      dateTime,
      date: (iso: string | number) => new Date(iso).toLocaleDateString(locale),
      time: (iso: string | number) => new Date(iso).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }),
      number: (n: number, digits = 0) => n.toLocaleString(locale, { minimumFractionDigits: digits, maximumFractionDigits: digits }),
      /** "5 min ago", "Never", or the date for anything older than a month. */
      ago(iso: string | null): string {
        if (!iso) return t('time.never');
        const s = (Date.now() - new Date(iso).getTime()) / 1000;
        if (s < 90) return t('time.justNow');
        if (s < 3600) return t('time.minutesAgo', { count: Math.round(s / 60) });
        if (s < 86400) return t('time.hoursAgo', { count: Math.round(s / 3600) });
        if (s < 86400 * 30) return t('time.daysAgo', { count: Math.round(s / 86400) });
        return new Date(iso).toLocaleDateString(locale);
      },
      duration(from: string | null, to: string | null): string {
        if (!from) return '';
        const s = Math.max(0, ((to ? new Date(to).getTime() : Date.now()) - new Date(from).getTime()) / 1000);
        const h = Math.floor(s / 3600);
        const m = Math.floor((s % 3600) / 60);
        const sec = Math.floor(s % 60);
        return h ? t('time.hm', { h, m }) : m ? t('time.ms', { m, s: sec }) : t('time.s', { s: sec });
      },
      bytes(n: number): string {
        if (n < 1024) return `${n} B`;
        if (n < 1048576) return `${(n / 1024).toLocaleString(locale, { maximumFractionDigits: 0 })} kB`;
        if (n < 1073741824) return `${(n / 1048576).toLocaleString(locale, { maximumFractionDigits: 1 })} MB`;
        return `${(n / 1073741824).toLocaleString(locale, { maximumFractionDigits: 2 })} GB`;
      },
    };
  }, [t, locale]);
}
