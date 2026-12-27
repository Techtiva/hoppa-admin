'use client';
import {
  Box, Button, Card, Chip, FormControlLabel, IconButton, InputAdornment, MenuItem, Stack, Switch, Table, TableBody,
  TableCell, TableContainer, TableHead, TablePagination, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import StarIcon from '@mui/icons-material/Star';
import StarBorderIcon from '@mui/icons-material/StarBorder';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOff';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMe } from '@/components/AppShell';
import ConnectDialog from '@/components/ConnectDialog';
import EditDeviceDialog from '@/components/EditDeviceDialog';
import GroupsDialog from '@/components/GroupsDialog';
import { useFormat } from '@/components/I18nProvider';
import { useNotify } from '@/components/Notify';
import OsIcon, { shortOs } from '@/components/OsIcon';
import QuickConnect from '@/components/QuickConnect';
import StatsCards from '@/components/StatsCards';
import { core } from '@/lib/api';
import { deviceName, fmtId } from '@/lib/format';
import type { Device, DevicePage, Group } from '@/lib/types';

const PIN_VISIBLE_MS = 60_000;
const PER_PAGE = 30;
const SEARCH_DELAY_MS = 300;

function OnlineDot({ online }: { online: boolean }) {
  const { t } = useTranslation();
  return (
    <Tooltip title={online ? t('addressBook.online') : t('addressBook.offline')}>
      <Box sx={{
        width: 10, height: 10, borderRadius: '50%',
        bgcolor: online ? 'success.main' : 'action.disabled',
        boxShadow: online ? (t) => `0 0 0 3px ${t.palette.success.main}33` : 'none',
      }} />
    </Tooltip>
  );
}

export default function AddressBookPage() {
  const me = useMe();
  const notify = useNotify();
  const { t } = useTranslation();
  const fmt = useFormat();
  const [data, setData] = useState<DevicePage | null>(null);
  const [groups, setGroups] = useState<Group[]>([]);
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [groupFilter, setGroupFilter] = useState('');
  const [onlineOnly, setOnlineOnly] = useState(false);
  const [favoritesOnly, setFavoritesOnly] = useState(false);
  const [page, setPage] = useState(0);
  const [connectTo, setConnectTo] = useState<Device | null>(null);
  const [editing, setEditing] = useState<Device | null>(null);
  const [groupsOpen, setGroupsOpen] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [pins, setPins] = useState<Record<string, string>>({});

  // Search once typing pauses, not on every keystroke.
  useEffect(() => {
    const t = setTimeout(() => {
      setQuery(search.trim());
      setPage(0);
    }, SEARCH_DELAY_MS);
    return () => clearTimeout(t);
  }, [search]);

  // Answers can arrive out of order while typing; only the newest request counts.
  const requestSeq = useRef(0);
  const load = useCallback(() => {
    const seq = ++requestSeq.current;
    Promise.all([
      core.devicePage({ q: query, group: groupFilter, online: onlineOnly, favorites: favoritesOnly, page, perPage: PER_PAGE }),
      core.groups(),
    ]).then(
      ([d, g]) => {
        if (seq !== requestSeq.current) return;
        // Devices can disappear between refreshes, so never stay past the last page.
        if (d.devices.length === 0 && d.total > 0 && page > 0) {
          setPage(Math.ceil(d.total / PER_PAGE) - 1);
          return;
        }
        setData(d);
        setGroups(g);
      },
      (e: Error) => notify(e.message, 'error'),
    );
  }, [query, groupFilter, onlineOnly, favoritesOnly, page, notify]);

  useEffect(() => {
    load();
    const t = setInterval(() => {
      if (!document.hidden) load();
    }, 10000);
    return () => clearInterval(t);
  }, [load]);

  const refresh = () => {
    load();
    setRefreshKey((k) => k + 1);
  };

  const hidePin = (id: string) => setPins((p) => {
    const next = { ...p };
    delete next[id];
    return next;
  });

  const revealPin = async (d: Device) => {
    try {
      const { pin } = await core.revealPin(d.id);
      setPins((p) => ({ ...p, [d.id]: pin }));
      setTimeout(() => hidePin(d.id), PIN_VISIBLE_MS);
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  const toggleFavorite = async (d: Device) => {
    const on = !d.favorite;
    setData((p) => p && { ...p, devices: p.devices.map((x) => (x.id === d.id ? { ...x, favorite: on } : x)) });
    try {
      await core.setFavorite(d.id, on);
      if (favoritesOnly) load();
    } catch (e) {
      notify((e as Error).message, 'error');
      load();
    }
  };

  const rows = data?.devices ?? [];
  const filtered = !!query || !!groupFilter || onlineOnly || favoritesOnly;

  const nameFor = (id: string) => {
    const d = rows.find((x) => x.id === id);
    return d ? deviceName(d) : fmtId(id);
  };

  const perm = me?.permissions;
  const pinReveal = !!me?.pin_reveal && !!perm?.reveal_pin;

  return (
    <Stack spacing={2}>
      {perm?.connect && <QuickConnect nameFor={nameFor} />}
      <StatsCards online={data?.online ?? 0} refreshKey={refreshKey} />
      <Card>
        <Stack direction="row" spacing={1.5} sx={{ p: 2, flexWrap: 'wrap', rowGap: 1.5, alignItems: 'center' }}>
          <TextField
            size="small" placeholder={t('addressBook.searchPlaceholder')} value={search}
            onChange={(e) => setSearch(e.target.value)} sx={{ flex: 1, minWidth: 220 }}
            slotProps={{ input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> } }}
          />
          <TextField select size="small" label={t('device.group')} value={groupFilter} onChange={(e) => { setGroupFilter(e.target.value); setPage(0); }} sx={{ minWidth: 180 }}
            slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}>
            <MenuItem value="">{t('addressBook.allGroups')}</MenuItem>
            <MenuItem value="none">{t('device.noGroup')}</MenuItem>
            {groups.map((g) => <MenuItem key={g.id} value={String(g.id)}>{g.name} ({g.devices})</MenuItem>)}
          </TextField>
          <FormControlLabel control={<Switch checked={onlineOnly} onChange={(e) => { setOnlineOnly(e.target.checked); setPage(0); }} />} label={t('addressBook.onlineOnly')} />
          <FormControlLabel control={<Switch checked={favoritesOnly} onChange={(e) => { setFavoritesOnly(e.target.checked); setPage(0); }} />} label={t('addressBook.favoritesOnly')} />
          {perm?.admin && <Button variant="outlined" onClick={() => setGroupsOpen(true)}>{t('addressBook.groupsButton')}</Button>}
        </Stack>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell padding="checkbox" />
                <TableCell padding="checkbox" />
                <TableCell>{t('addressBook.name')}</TableCell>
                <TableCell>{t('addressBook.id')}</TableCell>
                <TableCell>{t('addressBook.user')}</TableCell>
                <TableCell>{t('addressBook.os')}</TableCell>
                <TableCell>{t('addressBook.ip')}</TableCell>
                <TableCell>{t('device.group')}</TableCell>
                <TableCell>{t('addressBook.lastSeen')}</TableCell>
                {pinReveal && <TableCell>{t('addressBook.code')}</TableCell>}
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {rows.map((d) => (
                <TableRow key={d.id} hover>
                  <TableCell padding="checkbox" sx={{ pl: 2 }}><OnlineDot online={d.online} /></TableCell>
                  <TableCell padding="checkbox">
                    <Tooltip title={d.favorite ? t('favorites.remove') : t('favorites.add')}>
                      <IconButton size="small" onClick={() => toggleFavorite(d)} aria-label={d.favorite ? t('favorites.remove') : t('favorites.add')}
                        sx={{ color: d.favorite ? 'primary.main' : 'action.disabled' }}>
                        {d.favorite ? <StarIcon fontSize="small" /> : <StarBorderIcon fontSize="small" />}
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" sx={{ fontWeight: 600 }}>{deviceName(d)}</Typography>
                    {d.alias && d.hostname && <Typography variant="caption" color="text.secondary">{d.hostname}</Typography>}
                  </TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', whiteSpace: 'nowrap' }}>{fmtId(d.id)}</TableCell>
                  <TableCell>{d.user}</TableCell>
                  <TableCell sx={{ whiteSpace: 'nowrap' }}><OsIcon os={d.os} />{shortOs(d.os)}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace' }}>{d.local_ip || d.remote_ip}</TableCell>
                  <TableCell>{d.group_name}</TableCell>
                  <TableCell sx={{ whiteSpace: 'nowrap' }} title={d.last_seen ? fmt.dateTime(d.last_seen) : ''}>
                    {d.online ? t('addressBook.onlineNow') : fmt.ago(d.last_seen)}
                  </TableCell>
                  {pinReveal && (
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>
                      {pins[d.id] && d.online ? (
                        <>
                          <Chip label={pins[d.id]} size="small" color="primary"
                            sx={{ fontFamily: 'monospace', fontSize: 15, letterSpacing: 2 }} />
                          <Tooltip title={t('addressBook.hide')}>
                            <IconButton size="small" onClick={() => hidePin(d.id)}><VisibilityOffIcon fontSize="small" /></IconButton>
                          </Tooltip>
                        </>
                      ) : (
                        <Button size="small" variant="outlined" disabled={!d.online} onClick={() => revealPin(d)}>{t('addressBook.showCode')}</Button>
                      )}
                    </TableCell>
                  )}
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    {(perm?.edit_devices || perm?.admin) && <Button size="small" onClick={() => setEditing(d)}>{t('common.edit')}</Button>}
                    <Button size="small" variant="contained" disabled={!d.online || !perm?.connect} onClick={() => setConnectTo(d)} sx={{ ml: 1 }}>
                      {t('common.connect')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
              {data && rows.length === 0 && (
                <TableRow>
                  <TableCell colSpan={pinReveal ? 11 : 10} align="center" sx={{ py: 5, color: 'text.secondary' }}>
                    {filtered ? t('addressBook.noMatch') : t('addressBook.empty')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
        <TablePagination
          component="div" count={data?.total ?? 0} page={data ? page : 0} rowsPerPage={PER_PAGE} rowsPerPageOptions={[PER_PAGE]}
          onPageChange={(_, p) => setPage(p)}
        />
      </Card>

      <ConnectDialog
        key={connectTo?.id ?? 'none'}
        device={connectTo}
        initialPin={connectTo ? pins[connectTo.id] ?? '' : ''}
        onClose={(connected) => { setConnectTo(null); if (connected) setTimeout(refresh, 1500); }}
      />
      <EditDeviceDialog device={editing} groups={groups} onClose={(changed) => { setEditing(null); if (changed) refresh(); }} />
      <GroupsDialog open={groupsOpen} groups={groups} onClose={() => setGroupsOpen(false)} onChanged={load} />
    </Stack>
  );
}
