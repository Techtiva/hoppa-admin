'use client';
import {
  Box, Card, InputAdornment, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Typography,
} from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNotify } from '@/components/Notify';
import { core } from '@/lib/api';
import type { UserRow } from '@/lib/types';
import UserStatus from '@/components/UserStatus';
import { useFormat } from '@/components/I18nProvider';

export default function UsersPage() {
  const notify = useNotify();
  const { t } = useTranslation();
  const fmt = useFormat();
  const [users, setUsers] = useState<UserRow[] | null>(null);
  const [query, setQuery] = useState('');

  const load = useCallback(() => {
    core.users().then(setUsers, (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  useEffect(() => {
    load();
    const t = setInterval(() => { if (!document.hidden) load(); }, 15000);
    return () => clearInterval(t);
  }, [load]);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (users ?? []).filter((u) => !q || [u.name, u.email, u.role_name].some((v) => v.toLowerCase().includes(q)));
  }, [users, query]);

  const online = (users ?? []).filter((u) => u.signed_in && !u.disabled).length;

  return (
    <Card>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ p: 2, alignItems: { sm: 'center' } }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="h6">{t('users.title')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {users ? t('users.summary', { count: users.length, online }) : t('common.loading')} {t('users.rolesHint')}
          </Typography>
        </Box>
        <TextField size="small" placeholder={t('users.searchPlaceholder')} value={query} onChange={(e) => setQuery(e.target.value)}
          slotProps={{ input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> } }} />
      </Stack>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>{t('addressBook.name')}</TableCell>
              <TableCell>{t('users.role')}</TableCell>
              <TableCell>{t('sessions.statusLabel')}</TableCell>
              <TableCell>{t('users.method')}</TableCell>
              <TableCell>{t('users.lastLogin')}</TableCell>
              <TableCell>{t('users.lastActive')}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((u) => (
              <TableRow key={u.id} hover>
                <TableCell>
                  <Typography variant="body2" sx={{ fontWeight: 600 }}>{u.name || u.email}</Typography>
                  <Typography variant="caption" color="text.secondary">{u.email}</Typography>
                </TableCell>
                <TableCell>
                  {u.role_name || <Typography component="span" variant="body2" color="text.secondary">{t('common.noRole')}</Typography>}
                </TableCell>
                <TableCell><UserStatus u={u} /></TableCell>
                <TableCell>{u.auth_method ? t(`authMethod.${u.auth_method}`, { defaultValue: u.auth_method }) : '–'}</TableCell>
                <TableCell sx={{ whiteSpace: 'nowrap' }} title={u.last_login ? fmt.dateTime(u.last_login) : ''}>
                  {u.last_login ? fmt.ago(u.last_login) : '–'}
                </TableCell>
                <TableCell sx={{ whiteSpace: 'nowrap' }} title={u.last_seen ? fmt.dateTime(u.last_seen) : ''}>
                  {u.last_seen ? fmt.ago(u.last_seen) : '–'}
                </TableCell>
              </TableRow>
            ))}
            {users && rows.length === 0 && (
              <TableRow><TableCell colSpan={6} align="center" sx={{ py: 5, color: 'text.secondary' }}>{t('users.noMatch')}</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
    </Card>
  );
}
