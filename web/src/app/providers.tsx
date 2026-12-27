'use client';
import { CssBaseline, ThemeProvider } from '@mui/material';
import { useMemo, type ReactNode } from 'react';
import { BrandProvider } from '@/components/BrandProvider';
import { DialogProvider } from '@/components/Dialogs';
import { I18nProvider } from '@/components/I18nProvider';
import { NotifyProvider } from '@/components/Notify';
import type { Brand } from '@/lib/brand';
import type { LanguageInfo, Messages } from '@/lib/i18n';
import { createBrandTheme } from './theme';

export default function Providers({ brand, language, languages, messages, children }: {
  brand: Brand;
  language: LanguageInfo;
  languages: LanguageInfo[];
  messages: Messages;
  children: ReactNode;
}) {
  const theme = useMemo(() => createBrandTheme(brand, language.code), [brand, language.code]);
  return (
    <BrandProvider brand={brand} language={language.code}>
      <I18nProvider language={language} languages={languages} messages={messages}>
      <ThemeProvider theme={theme} defaultMode="light" disableTransitionOnChange>
        <CssBaseline />
        <NotifyProvider>
          <DialogProvider>{children}</DialogProvider>
        </NotifyProvider>
      </ThemeProvider>
      </I18nProvider>
    </BrandProvider>
  );
}
