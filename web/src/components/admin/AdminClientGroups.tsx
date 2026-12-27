'use client';
import {
  Box, Button, Card, IconButton, InputAdornment, MenuItem, Stack, Table, TableBody, TableCell, TableContainer, TableHead,
  TablePagination, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import DeleteIcon from '@mui/icons-material/DeleteOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import SearchIcon from '@mui/icons-material/Search';
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import { deviceName, fmtId } from '@/lib/format';
import type { DevicePage, Group } from '@/lib/types';
import { useConfirm, usePrompt } from '../Dialogs';
import { useNotify } from '../Notify';
import OsIcon, { shortOs } from '../OsIcon';

const PER_PAGE = 50;
const SEARCH_DELAY_MS = 300;

/** Client groups and which clients belong to them (administrators only). */
export default function AdminClientGroups({ groups, onChanged }: {
  groups: Group[];
  onChanged: () => void;
}) {
  const notify = useNotify();
  const confirm = useConfirm();
  const prompt = usePrompt();
  const { t } = useTranslation();
  const [name, setName] = useState('');
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [groupFilter, setGroupFilter] = useState('');
  const [page, setPage] = useState(0);
  const [data, setData] = useState<DevicePage | null>(null);

  // Search once typing pauses, not on every keystroke.
  useEffect(() => {
    const timer = setTimeout(() => { setQuery(search.trim()); setPage(0); }, SEARCH_DELAY_MS);
    return () => clearTimeout(timer);
  }, [search]);

  // Answers can arrive out of order while typing; only the newest request counts.
  const requestSeq = useRef(0);
  const load = useCallback(() => {
    const seq = ++requestSeq.current;
    core.devicePage({ q: query, group: groupFilter, page, perPage: PER_PAGE }).then(
      (d) => {
        if (seq !== requestSeq.current) return;
        // A client moved out of the filtered group can empty the last page.
        if (d.devices.length === 0 && d.total > 0 && page > 0) {
          setPage(Math.ceil(d.total / PER_PAGE) - 1);
          return;
        }
        setData(d);
      },
      (e: Error) => notify(e.message, 'error'),
    );
  }, [query, groupFilter, page, notify]);

  useEffect(() => {
    load();
  }, [load]);

  async function run(action: () => Promise<unknown>) {
    try {
      await action();
      onChanged();
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  function add(e: FormEvent) {
    e.preventDefault();
    if (name.trim()) run(async () => { await core.createGroup(name.trim()); setName(''); });
  }

  return (
    <Stack spacing={2}>
      <Card>
        <Stack direction={{ xs: 'column', md: 'row' }} spacing={2} sx={{ p: 2, alignItems: { md: 'center' } }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">{t('groups.title')}</Typography>
            <Typography variant="body2" color="text.secondary">
              {t('groups.adminHelp')}
            </Typography>
          </Box>
          <Stack component="form" direction="row" spacing={1} onSubmit={add}>
            <TextField size="small" label={t('groups.newGroup')} value={name} onChange={(e) => setName(e.target.value)}
              slotProps={{ htmlInput: { maxLength: 128 } }} />
            <Button type="submit" variant="contained">{t('groups.create')}</Button>
          </Stack>
        </Stack>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow><TableCell>{t('device.group')}</TableCell><TableCell align="right">{t('roles.clients')}</TableCell><TableCell /></TableRow>
            </TableHead>
            <TableBody>
              {groups.map((g) => (
                <TableRow key={g.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{g.name}</TableCell>
                  <TableCell align="right">{g.devices}</TableCell>
                  <TableCell align="right">
                    <Tooltip title={t('groups.rename')}>
                      <IconButton size="small" onClick={async () => {
                        const n = await prompt({ title: t('groups.renameTitle'), label: t('groups.newName'), initial: g.name });
                        if (n) run(() => core.renameGroup(g.id, n));
                      }}><EditIcon fontSize="small" /></IconButton>
                    </Tooltip>
                    <Tooltip title={t('common.delete')}>
                      <IconButton size="small" onClick={async () => {
                        const ok = await confirm({ title: t('groups.deleteTitle', { name: g.name }), message: t('groups.deleteMessageAdmin'), confirmText: t('common.delete'), danger: true });
                        if (ok) run(() => core.deleteGroup(g.id));
                      }}><DeleteIcon fontSize="small" /></IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {groups.length === 0 && (
                <TableRow><TableCell colSpan={3} align="center" sx={{ py: 4, color: 'text.secondary' }}>{t('groups.none')}</TableCell></TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </Card>

      <Card>
        <Stack direction="row" spacing={1.5} sx={{ p: 2, flexWrap: 'wrap', rowGap: 1.5, alignItems: 'center' }}>
          <Typography variant="h6" sx={{ flex: 1, minWidth: 200 }}>{t('groups.membership')}</Typography>
          <TextField size="small" placeholder={t('groups.searchClient')} value={search} onChange={(e) => setSearch(e.target.value)}
            slotProps={{ input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> } }} />
          <TextField select size="small" label={t('groups.show')} value={groupFilter} onChange={(e) => { setGroupFilter(e.target.value); setPage(0); }} sx={{ minWidth: 180 }}
            slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}>
            <MenuItem value="">{t('notices.allClients')}</MenuItem>
            <MenuItem value="none">{t('groups.withoutGroup')}</MenuItem>
            {groups.map((g) => <MenuItem key={g.id} value={String(g.id)}>{g.name}</MenuItem>)}
          </TextField>
        </Stack>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow><TableCell>{t('groups.client')}</TableCell><TableCell>{t('addressBook.id')}</TableCell><TableCell>{t('addressBook.os')}</TableCell><TableCell>{t('device.group')}</TableCell></TableRow>
            </TableHead>
            <TableBody>
              {(data?.devices ?? []).map((d) => (
                <TableRow key={d.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{deviceName(d)}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace' }}>{fmtId(d.id)}</TableCell>
                  <TableCell sx={{ whiteSpace: 'nowrap' }}><OsIcon os={d.os} />{shortOs(d.os)}</TableCell>
                  <TableCell sx={{ minWidth: 200 }}>
                    <TextField select size="small" fullWidth value={d.group_id == null ? '' : String(d.group_id)}
                      slotProps={{ select: { displayEmpty: true } }}
                      onChange={(e) => run(() => core.setDeviceGroup(d.id, e.target.value ? Number(e.target.value) : null))}>
                      <MenuItem value=""><em>{t('device.noGroup')}</em></MenuItem>
                      {groups.map((g) => <MenuItem key={g.id} value={String(g.id)}>{g.name}</MenuItem>)}
                    </TextField>
                  </TableCell>
                </TableRow>
              ))}
              {data && data.devices.length === 0 && (
                <TableRow><TableCell colSpan={4} align="center" sx={{ py: 4, color: 'text.secondary' }}>{t('groups.noClients')}</TableCell></TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
        <TablePagination
          component="div" count={data?.total ?? 0} page={data ? page : 0} rowsPerPage={PER_PAGE} rowsPerPageOptions={[PER_PAGE]}
          onPageChange={(_, p) => setPage(p)}
        />
      </Card>
    </Stack>
  );
}
