import type { Metadata } from 'next';
import { AppRouterCacheProvider } from '@mui/material-nextjs/v16-appRouter';
import InitColorSchemeScript from '@mui/material/InitColorSchemeScript';
import { Asap } from 'next/font/google';
import { connection } from 'next/server';
import { Suspense, type ReactNode } from 'react';
import { brandName } from '@/lib/brand';
import { getBrand } from '@/lib/server/brand';
import { currentLanguage, languages, messages } from '@/lib/server/i18n';
import Providers from './providers';

// Downloaded at build time and served by the console, so browsers never
// contact Google (often blocked on corporate networks).
const asap = Asap({ subsets: ['latin'], display: 'swap', variable: '--font-asap' });

// The brand is read per request (from BRAND_DIR), never baked in at build
// time, so one image serves every organisation.
export async function generateMetadata(): Promise<Metadata> {
  await connection();
  const brand = await getBrand();
  const icon = `/brand/${brand.favicon ?? 'logo.svg'}`;
  return { title: brandName(brand), description: brand.tagline, icons: { icon } };
}

async function Branded({ children }: { children: ReactNode }) {
  await connection();
  const [brand, language, available] = await Promise.all([getBrand(), currentLanguage(), languages()]);
  return (
    <Providers brand={brand} language={language} languages={available} messages={await messages(language.code)}>
      {children}
    </Providers>
  );
}

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={asap.variable} suppressHydrationWarning>
      <body>
        {/* Applies the saved light/dark choice before the page paints, so there is no flash. */}
        <InitColorSchemeScript attribute="class" defaultMode="light" />
        <AppRouterCacheProvider>
          <Suspense>
            <Branded>{children}</Branded>
          </Suspense>
        </AppRouterCacheProvider>
      </body>
    </html>
  );
}
