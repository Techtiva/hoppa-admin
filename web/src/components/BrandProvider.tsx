'use client';
import { createContext, useContext, useEffect, type ReactNode } from 'react';
import type { Brand } from '@/lib/brand';

const BrandContext = createContext<Brand | null>(null);

export function BrandProvider({ brand, language, children }: { brand: Brand; language: string; children: ReactNode }) {
  useEffect(() => {
    document.documentElement.lang = language;
  }, [language]);
  return <BrandContext.Provider value={brand}>{children}</BrandContext.Provider>;
}

/** The active brand (name, colours, logos); always set inside the root layout. */
export function useBrand(): Brand {
  const brand = useContext(BrandContext);
  if (!brand) throw new Error('useBrand outside BrandProvider');
  return brand;
}
