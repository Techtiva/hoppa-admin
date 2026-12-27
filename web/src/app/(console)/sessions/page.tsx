'use client';
import {
  Box, Button, Card, Checkbox, Chip, FormControlLabel, ListItemText, MenuItem, Stack, Switch, Table, TableBody, TableCell,
  TableContainer, TableHead, TablePagination, TableRow, TextField, Typography,
} from '@mui/material';
import Link from 'next/link';
import { useCallback, useEffect, useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { useMe } from '@/components/AppShell';
import { useFormat } from '@/components/I18nProvider';
import { useNotify } from '@/components/Notify';
import { core } from '@/lib/api';
import { fmtId } from '@/lib/format';
import type { Prefs, SessionLogPage } from '@/lib/types';

const PER_PAGE = 50;

const statuses = ['requested', 'active', 'ended', 'wrong_pin', 'rejected', 'offline', 'no_answer', 'timeout', 'interrupted', 'pin_revealed'];

const statusColor: Record<string, 'success' | 'error' | 'primary' | 'warning' | 'default'> = {
  pin_revealed: 'warning',
  active: 'primary',
  ended: 'success',
  wrong_pin: 'error',
  rejected: 'error',
  offline: 'error',
  no_answer: 'error',
  timeout: 'error',
  interrupted: 'error',
};

export default function SessionsPage() {
  const me = useMe();
  const notify = useNotify();
  const { t } = useTranslation();
  const fmt = useFormat();
  const statusLabel = (s: string) => t(`sessions.status.${s}`, { defaultValue: s });
  const [data, setData] = useState<SessionLogPage | null>(null);
  const [prefs, setPrefs] = useState<Prefs | null>(null);
  const [mine, setMine] = useState(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [page, setPage] = useState(0);

  const load = useCallback(() => {
    core.sessions({ mine, statuses: selected, page, perPage: PER_PAGE }).then(setData, (e: Error) => notify(e.message, 'error'));
  }, [mine, selected, page, notify]);

  useEffect(load, [load]);
  useEffect(() => {
    core.prefs().then(setPrefs, (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  const show = {
    device: prefs?.log_show_device ?? true,
    user: prefs?.log_show_user ?? true,
    ip: prefs?.log_show_ip ?? true,
    duration: prefs?.log_show_duration ?? true,
    data: prefs?.log_show_data ?? true,
  };
  const columns = 2 + Object.values(show).filter(Boolean).length;
  const rows = data?.entries;

  return (
    <Card>
      <Stack direction="row" spacing={2} sx={{ p: 2, alignItems: 'center', flexWrap: 'wrap', rowGap: 1.5 }}>
        <Box sx={{ flex: 1, minWidth: 240 }}>
          <Typography variant="h6">{t('sessions.title')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {me?.permissions.view_all_sessions ? t('sessions.descAll') : t('sessions.descMine')}
            {' '}<Trans i18nKey="sessions.columnsHint" components={{ link: <Link href="/profile" style={{ color: 'inherit' }} /> }} />
          </Typography>
        </Box>
        <TextField
          select size="small" label={t('sessions.statusLabel')} value={selected} sx={{ minWidth: 200 }}
          onChange={(e) => {
            const v = e.target.value as unknown as string[] | string;
            setSelected(typeof v === 'string' ? v.split(',') : v);
            setPage(0);
          }}
          slotProps={{
            inputLabel: { shrink: true },
            select: {
              multiple: true,
              displayEmpty: true,
              renderValue: (sel) => {
                const s = sel as string[];
                if (!s.length) return t('sessions.allStatuses');
                return s.length === 1 ? statusLabel(s[0]) : t('sessions.nStatuses', { count: s.length });
              },
            },
          }}
        >
          {statuses.map((key) => (
            <MenuItem key={key} value={key} dense>
              <Checkbox size="small" checked={selected.includes(key)} sx={{ p: 0.5, mr: 1 }} />
              <ListItemText primary={statusLabel(key)} />
            </MenuItem>
          ))}
        </TextField>
        {selected.length > 0 && <Button onClick={() => { setSelected([]); setPage(0); }}>{t('sessions.clearFilter')}</Button>}
        {me?.permissions.view_all_sessions && (
          <FormControlLabel control={<Switch checked={mine} onChange={(e) => { setMine(e.target.checked); setPage(0); }} />} label={t('sessions.mineOnly')} />
        )}
        <Button variant="outlined" onClick={load}>{t('common.refresh')}</Button>
      </Stack>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>{t('sessions.started')}</TableCell>
              {show.device && <TableCell>{t('sessions.device')}</TableCell>}
              {show.user && <TableCell>{t('sessions.technician')}</TableCell>}
              {show.ip && <TableCell>{t('sessions.from')}</TableCell>}
              <TableCell>{t('sessions.statusLabel')}</TableCell>
              {show.duration && <TableCell>{t('sessions.duration')}</TableCell>}
              {show.data && <TableCell align="right">{t('sessions.data')}</TableCell>}
            </TableRow>
          </TableHead>
          <TableBody>
            {(rows ?? []).map((s) => (
              <TableRow key={s.id} hover>
                <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTime(s.started_at)}</TableCell>
                {show.device && (
                  <TableCell title={`ID ${fmtId(s.device_id)}`}>
                    {s.device_name || <Box component="span" sx={{ color: 'text.secondary' }}>{t('sessions.deletedDevice')}</Box>}
                  </TableCell>
                )}
                {show.user && <TableCell>{s.user_name}</TableCell>}
                {show.ip && <TableCell sx={{ fontFamily: 'monospace' }}>{s.client_ip}</TableCell>}
                <TableCell>
                  <Chip size="small" variant="outlined" label={statusLabel(s.status)} color={statusColor[s.status] ?? 'default'} />
                </TableCell>
                {show.duration && <TableCell>{s.connected_at ? fmt.duration(s.connected_at, s.ended_at) : ''}</TableCell>}
                {show.data && <TableCell align="right">{s.bytes_down ? fmt.bytes(s.bytes_down + s.bytes_up) : ''}</TableCell>}
              </TableRow>
            ))}
            {rows && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={columns} align="center" sx={{ py: 5, color: 'text.secondary' }}>
                  {selected.length ? t('sessions.noMatch') : t('sessions.empty')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        component="div" count={data?.total ?? 0} page={page} rowsPerPage={PER_PAGE} rowsPerPageOptions={[PER_PAGE]}
        onPageChange={(_, p) => setPage(p)}
      />
    </Card>
  );
}
