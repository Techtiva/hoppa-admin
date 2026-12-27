'use client';
import {
  Autocomplete, Box, Button, Card, CardContent, Chip, FormControlLabel, Grid, IconButton, MenuItem, Stack, Switch, Table, TableBody,
  TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import StarIcon from '@mui/icons-material/Star';
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { useMe } from '@/components/AppShell';
import ConnectDialog from '@/components/ConnectDialog';
import { useFormat, useLanguage } from '@/components/I18nProvider';
import { useNotify } from '@/components/Notify';
import { core } from '@/lib/api';
import { deviceName, fmtId } from '@/lib/format';
import { storeLanguage } from '@/lib/i18n';
import type { Device, Prefs } from '@/lib/types';

const MAX_FAVORITES = 200;

type ColumnPref = Exclude<keyof Prefs, 'language'>;
const logColumns: { key: ColumnPref; name: string }[] = [
  { key: 'log_show_device', name: 'device' },
  { key: 'log_show_user', name: 'user' },
  { key: 'log_show_ip', name: 'ip' },
  { key: 'log_show_duration', name: 'duration' },
  { key: 'log_show_data', name: 'data' },
];

export default function ProfilePage() {
  const me = useMe();
  const notify = useNotify();
  const { t } = useTranslation();
  const fmt = useFormat();
  const language = useLanguage();
  const [prefs, setPrefs] = useState<Prefs | null>(null);
  const [devices, setDevices] = useState<Device[] | null>(null);
  const [adding, setAdding] = useState<Device | null>(null);
  const [addSearch, setAddSearch] = useState('');
  const [candidates, setCandidates] = useState<Device[]>([]);
  const [connectTo, setConnectTo] = useState<Device | null>(null);

  const loadDevices = useCallback(() => {
    core.devicePage({ favorites: true, page: 0, perPage: MAX_FAVORITES }).then((p) => setDevices(p.devices), (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  // The add box searches the server as the technician types.
  useEffect(() => {
    const timer = setTimeout(() => {
      core.devicePage({ q: addSearch.trim(), page: 0, perPage: 20 })
        .then((p) => setCandidates(p.devices.filter((d) => !d.favorite)), (e: Error) => notify(e.message, 'error'));
    }, 300);
    return () => clearTimeout(timer);
  }, [addSearch, notify]);

  useEffect(() => {
    core.prefs().then(setPrefs, (e: Error) => notify(e.message, 'error'));
    loadDevices();
  }, [loadDevices, notify]);

  const savePref = async (key: ColumnPref, value: boolean) => {
    if (!prefs) return;
    const next = { ...prefs, [key]: value };
    setPrefs(next);
    try {
      setPrefs(await core.savePrefs(next));
      notify(t('profile.saved'), 'success');
    } catch (e) {
      setPrefs(prefs);
      notify((e as Error).message, 'error');
    }
  };

  // Stored in the profile (follows the user) and in a cookie (read by the server when rendering).
  const changeLanguage = async (code: string) => {
    if (!prefs || code === language.current.code) return;
    try {
      await core.savePrefs({ ...prefs, language: code });
      storeLanguage(code);
      window.location.reload();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  const setFavorite = async (d: Device, on: boolean) => {
    try {
      await core.setFavorite(d.id, on);
      setDevices((list) => list && (on ? [...list, { ...d, favorite: true }] : list.filter((x) => x.id !== d.id)));
      setCandidates((list) => (on ? list.filter((x) => x.id !== d.id) : list));
      notify(t(on ? 'favorites.added' : 'favorites.removed', { name: deviceName(d) }), 'success');
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  const favorites = useMemo(
    () => [...(devices ?? [])].sort((a, b) => deviceName(a).localeCompare(deviceName(b), language.current.locale)),
    [devices, language],
  );

  return (
    <Stack spacing={2}>
      <Grid container spacing={2}>
        <Grid size={{ xs: 12, md: 5 }}>
          <Card sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="h6" gutterBottom>{t('shell.profile')}</Typography>
              {me && (
                <Stack spacing={1.25}>
                  <Box>
                    <Typography variant="caption" color="text.secondary">{t('addressBook.name')}</Typography>
                    <Typography>{me.name || '–'}</Typography>
                  </Box>
                  <Box>
                    <Typography variant="caption" color="text.secondary">{t('profile.email')}</Typography>
                    <Typography>{me.email || '–'}</Typography>
                  </Box>
                  <Box>
                    <Typography variant="caption" color="text.secondary">{t('users.role')}</Typography>
                    <Box><Chip size="small" label={me.role_name || t('common.noRole')} color={me.permissions.admin ? 'primary' : 'default'} /></Box>
                  </Box>
                  {me.auth_method && (
                    <Box>
                      <Typography variant="caption" color="text.secondary">{t('profile.signedInWith')}</Typography>
                      <Typography>{t(`authMethod.${me.auth_method}`, { defaultValue: me.auth_method })}</Typography>
                    </Box>
                  )}
                  <TextField select size="small" label={t('profile.language')} value={language.current.code}
                    disabled={!prefs || language.available.length < 2} onChange={(e) => changeLanguage(e.target.value)}
                    helperText={t('profile.languageHelp')} sx={{ maxWidth: 260 }}>
                    {language.available.map((l) => <MenuItem key={l.code} value={l.code}>{l.name}</MenuItem>)}
                  </TextField>
                  {me.local && <ChangePassword />}
                </Stack>
              )}
            </CardContent>
          </Card>
        </Grid>
        <Grid size={{ xs: 12, md: 7 }}>
          <Card sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="h6">{t('profile.columnsTitle')}</Typography>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                {t('profile.columnsHelp')}
              </Typography>
              <Stack>
                {logColumns.map((c) => (
                  <FormControlLabel
                    key={c.key}
                    disabled={!prefs}
                    control={<Switch checked={prefs?.[c.key] ?? true} onChange={(e) => savePref(c.key, e.target.checked)} />}
                    label={
                      <Box>
                        <Typography variant="body2">{t(`profile.columns.${c.name}`)}</Typography>
                        <Typography variant="caption" color="text.secondary">{t(`profile.columns.${c.name}Help`)}</Typography>
                      </Box>
                    }
                    sx={{ my: 0.25 }}
                  />
                ))}
              </Stack>
            </CardContent>
          </Card>
        </Grid>
      </Grid>

      <Card>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ p: 2, alignItems: { sm: 'center' } }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">{t('favorites.title')}</Typography>
            <Typography variant="body2" color="text.secondary">
              {t('favorites.help')}
            </Typography>
          </Box>
          <Autocomplete
            size="small" sx={{ minWidth: 280 }} options={candidates} value={adding}
            onChange={(_, d) => { if (d) { setFavorite(d, true); setAdding(null); } }}
            onInputChange={(_, v, reason) => { if (reason !== 'reset') setAddSearch(v); }}
            filterOptions={(x) => x}
            getOptionLabel={(d) => `${deviceName(d)} (${fmtId(d.id)})`}
            isOptionEqualToValue={(a, b) => a.id === b.id}
            noOptionsText={t('favorites.noMore')}
            renderInput={(params) => <TextField {...params} label={t('favorites.addLabel')} placeholder={t('favorites.searchPlaceholder')} />}
          />
        </Stack>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>{t('addressBook.name')}</TableCell>
                <TableCell>{t('addressBook.id')}</TableCell>
                <TableCell>{t('addressBook.user')}</TableCell>
                <TableCell>{t('device.group')}</TableCell>
                <TableCell>{t('addressBook.lastSeen')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {favorites.map((d) => (
                <TableRow key={d.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{deviceName(d)}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', whiteSpace: 'nowrap' }}>{fmtId(d.id)}</TableCell>
                  <TableCell>{d.user}</TableCell>
                  <TableCell>{d.group_name}</TableCell>
                  <TableCell sx={{ whiteSpace: 'nowrap' }}>{d.online ? t('addressBook.onlineNow') : fmt.ago(d.last_seen)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title={t('favorites.remove')}>
                      <IconButton size="small" onClick={() => setFavorite(d, false)} aria-label={t('favorites.remove')} sx={{ color: 'primary.main' }}>
                        <StarIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Button size="small" variant="contained" disabled={!d.online || !me?.permissions.connect} onClick={() => setConnectTo(d)} sx={{ ml: 1 }}>
                      {t('common.connect')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
              {devices && favorites.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} align="center" sx={{ py: 5, color: 'text.secondary' }}>
                    {t('favorites.empty')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </Card>

      <ConnectDialog
        key={connectTo?.id ?? 'none'}
        device={connectTo}
        initialPin=""
        onClose={(connected) => { setConnectTo(null); if (connected) setTimeout(loadDevices, 1500); }}
      />
    </Stack>
  );
}

function ChangePassword() {
  const { t } = useTranslation();
  const notify = useNotify();
  const [form, setForm] = useState({ current: '', next: '', confirm: '' });
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (form.next !== form.confirm) {
      notify(t('setup.mismatch'), 'error');
      return;
    }
    try {
      await core.changePassword(form.current, form.next);
      setForm({ current: '', next: '', confirm: '' });
      notify(t('profile.passwordChanged'), 'success');
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  return (
    <Stack component="form" spacing={1.25} onSubmit={submit} sx={{ maxWidth: 320, pt: 1 }}>
      <Typography variant="subtitle2">{t('profile.changePassword')}</Typography>
      <TextField size="small" type="password" label={t('profile.currentPassword')} value={form.current} onChange={set('current')}
        autoComplete="current-password" required />
      <TextField size="small" type="password" label={t('adminUsers.newPassword')} value={form.next} onChange={set('next')}
        helperText={t('setup.passwordHelp')} autoComplete="new-password" required />
      <TextField size="small" type="password" label={t('setup.confirm')} value={form.confirm} onChange={set('confirm')}
        autoComplete="new-password" required />
      <Box><Button type="submit" variant="outlined">{t('profile.changePassword')}</Button></Box>
    </Stack>
  );
}
