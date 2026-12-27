'use client';
import { IconButton, Tooltip } from '@mui/material';
import { useColorScheme } from '@mui/material/styles';
import DarkModeIcon from '@mui/icons-material/DarkModeOutlined';
import LightModeIcon from '@mui/icons-material/LightModeOutlined';
import { useTranslation } from 'react-i18next';

/** Switches between light (default) and dark mode for the console and the viewer. */
export default function ThemeToggle({ color = 'inherit' }: { color?: 'inherit' | 'default' }) {
  const { mode, setMode } = useColorScheme();
  const { t } = useTranslation();
  if (!mode) return null; // not known until the page has loaded in the browser
  const dark = mode === 'dark';
  return (
    <Tooltip title={dark ? t('theme.toLight') : t('theme.toDark')}>
      <IconButton color={color} size="small" aria-label={dark ? t('theme.light') : t('theme.dark')} onClick={() => setMode(dark ? 'light' : 'dark')}>
        {dark ? <LightModeIcon fontSize="small" /> : <DarkModeIcon fontSize="small" />}
      </IconButton>
    </Tooltip>
  );
}
