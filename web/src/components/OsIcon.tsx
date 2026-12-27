'use client';
import { Box, Tooltip } from '@mui/material';
import AppleIcon from '@mui/icons-material/Apple';
import ComputerIcon from '@mui/icons-material/Computer';
import { useTranslation } from 'react-i18next';

function WindowsLogo() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
      <rect x="0" y="0" width="7.5" height="7.5" fill="#0078D4" />
      <rect x="8.5" y="0" width="7.5" height="7.5" fill="#0078D4" />
      <rect x="0" y="8.5" width="7.5" height="7.5" fill="#0078D4" />
      <rect x="8.5" y="8.5" width="7.5" height="7.5" fill="#0078D4" />
    </svg>
  );
}

function TuxLogo() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
      <ellipse cx="8" cy="9.5" rx="5" ry="6" fill="#1f2a33" />
      <ellipse cx="8" cy="10.5" rx="3.2" ry="4.3" fill="#fff" />
      <circle cx="6.6" cy="5" r="0.9" fill="#fff" />
      <circle cx="9.4" cy="5" r="0.9" fill="#fff" />
      <path d="M6.6 6.6 8 7.8l1.4-1.2z" fill="#F2B705" />
    </svg>
  );
}

/** Operating system logo, with the full OS description as tooltip. */
export default function OsIcon({ os }: { os: string }) {
  const { t } = useTranslation();
  const o = os.toLowerCase();
  const icon = o.includes('windows') ? <WindowsLogo />
    : o.includes('mac') || o.includes('darwin') ? <AppleIcon sx={{ fontSize: 18 }} />
    : o.includes('linux') || o.includes('ubuntu') || o.includes('debian') ? <TuxLogo />
    : <ComputerIcon sx={{ fontSize: 18, color: 'text.secondary' }} />;
  return (
    <Tooltip title={os || t('device.unknownOs')}>
      <Box component="span" sx={{ display: 'inline-flex', verticalAlign: 'middle', mr: 1 }}>{icon}</Box>
    </Tooltip>
  );
}

/** Short OS label for the table, e.g. "Windows 11 Pro". */
export function shortOs(os: string): string {
  return os.replace(/\s*\(build \d+\)\s*$/, '').replace(/\s+\d{2}H\d$/, '');
}
