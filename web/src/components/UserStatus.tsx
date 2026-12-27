'use client';
import { Chip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { UserRow } from '@/lib/types';

/** Sign-in state of a user: disabled, in a remote session, active, signed in or out. */
export default function UserStatus({ u }: { u: UserRow }) {
  const { t } = useTranslation();
  if (u.disabled) return <Chip size="small" color="error" variant="outlined" label={t('userStatus.disabled')} />;
  if (u.active_sessions > 0) {
    return <Chip size="small" color="primary" label={t('userStatus.inSession', { count: u.active_sessions })} />;
  }
  if (!u.last_login) return <Chip size="small" variant="outlined" label={t('userStatus.neverSignedIn')} />;
  if (u.signed_in && u.active) return <Chip size="small" color="success" label={t('userStatus.active')} />;
  if (u.signed_in) return <Chip size="small" color="success" variant="outlined" label={t('userStatus.signedIn')} />;
  return <Chip size="small" variant="outlined" label={t('userStatus.signedOut')} />;
}
