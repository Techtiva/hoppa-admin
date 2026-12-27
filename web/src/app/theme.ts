'use client';
import { createTheme } from '@mui/material/styles';
import { enUS, svSE } from '@mui/material/locale';
import type { Brand } from '@/lib/brand';

// Asap is self-hosted through next/font (see layout.tsx); system fonts are the fallback.
const fontFamily = 'var(--font-asap), "Segoe UI", system-ui, -apple-system, Roboto, "Helvetica Neue", Arial, sans-serif';

const muiLocales: Record<string, typeof enUS> = { en: enUS, sv: svSE };

/**
 * The console theme in the brand's colours. Errors keep a standard red so
 * they are never mistaken for a brand colour. Light is the default; the user
 * can switch to dark (ThemeToggle), stored by MUI in localStorage.
 */
export function createBrandTheme(brand: Brand, language: string) {
  const c = brand.colors;
  const shared = {
    primary: { main: c.primary, dark: c.primaryDark, contrastText: '#ffffff' },
    secondary: { main: c.secondary, light: c.secondaryLight, contrastText: '#ffffff' },
    success: { main: c.secondary, light: c.secondaryLight, contrastText: '#ffffff' },
    info: { main: c.secondary, light: c.secondaryLight, contrastText: '#ffffff' },
    warning: { main: c.warning, light: c.warningLight, contrastText: '#1f2a33' },
    error: { main: '#c62828' },
  };
  return createTheme({
    cssVariables: { colorSchemeSelector: 'class' },
    colorSchemes: {
      light: {
        palette: {
          ...shared,
          divider: c.divider,
          background: { default: '#f5f7f9', paper: '#ffffff' },
          text: { primary: '#1f2a33', secondary: '#5b6a75' },
        },
      },
      dark: {
        palette: {
          ...shared,
          divider: '#33404b',
          background: { default: '#11161b', paper: '#192028' },
          text: { primary: '#e6ebef', secondary: '#9eabb6' },
        },
      },
    },
    typography: {
      fontFamily,
      button: { textTransform: 'none', fontWeight: 600 },
      h6: { fontWeight: 600 },
    },
    shape: { borderRadius: 6 },
    components: {
      MuiCard: {
        defaultProps: { variant: 'outlined' },
        styleOverrides: { root: ({ theme }) => ({ borderColor: theme.vars.palette.divider }) },
      },
      MuiTableCell: {
        styleOverrides: {
          // The dark accent is too dark on the dark background; the plain one reads well there.
          head: ({ theme }) => ({ fontWeight: 600, color: c.primaryDark, ...theme.applyStyles('dark', { color: c.primary }) }),
          root: ({ theme }) => ({ borderColor: theme.vars.palette.divider }),
        },
      },
      MuiTab: { styleOverrides: { root: { fontWeight: 600 } } },
      MuiAlert: {
        variants: [
          { props: { severity: 'warning', variant: 'standard' }, style: { backgroundColor: c.warningLight, color: '#1f2a33' } },
        ],
      },
    },
  }, muiLocales[language.slice(0, 2)] ?? enUS);
}
