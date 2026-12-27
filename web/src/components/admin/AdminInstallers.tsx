'use client';
import {
  Alert, Box, Button, Card, CardActionArea, CardContent, Chip, CircularProgress, Dialog, DialogActions, DialogContent,
  DialogTitle, FormControlLabel, IconButton, MenuItem, Radio, RadioGroup, Stack, Switch, Table, TableBody, TableCell,
  TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import AppleIcon from '@mui/icons-material/Apple';
import DeleteIcon from '@mui/icons-material/DeleteOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import KeyIcon from '@mui/icons-material/KeyOutlined';
import LinuxIcon from '@mui/icons-material/TerminalOutlined';
import UploadIcon from '@mui/icons-material/UploadFileOutlined';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { Group, InstallerInput, InstallerProfile, InstallersPage } from '@/lib/types';
import { useConfirm } from '../Dialogs';
import { useFormat } from '../I18nProvider';
import { useNotify } from '../Notify';

type OS = 'windows' | 'macos' | 'linux';

function WindowsTileLogo() {
  return (
    <svg width="36" height="36" viewBox="0 0 21 21" aria-hidden="true">
      <rect x="1" y="1" width="9" height="9" fill="#00a4ef" />
      <rect x="11" y="1" width="9" height="9" fill="#00a4ef" />
      <rect x="1" y="11" width="9" height="9" fill="#00a4ef" />
      <rect x="11" y="11" width="9" height="9" fill="#00a4ef" />
    </svg>
  );
}

/** Administration > Clients > installers: the OS, the agent release, and installer profiles. */
export default function AdminInstallers() {
  const { t } = useTranslation();
  const fmt = useFormat();
  const notify = useNotify();
  const confirm = useConfirm();
  const [os, setOS] = useState<OS>('windows');
  const [page, setPage] = useState<InstallersPage | null>(null);
  const [groups, setGroups] = useState<Group[]>([]);
  const [editing, setEditing] = useState<InstallerProfile | 'new' | null>(null);
  const [uploading, setUploading] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);

  const load = useCallback(() => {
    Promise.all([core.installers(), core.groups()]).then(([p, g]) => { setPage(p); setGroups(g); }, (e: Error) => notify(e.message, 'error'));
  }, [notify]);
  useEffect(load, [load]);

  async function upload(file: File) {
    setUploading(true);
    try {
      const m = await core.uploadAgentRelease(file);
      notify(t('installers.uploaded', { version: m.version, product: m.product }), 'success');
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
    setUploading(false);
  }

  async function newToken(p: InstallerProfile) {
    if (!(await confirm({ title: t('installers.newTokenTitle', { name: p.name }), message: t('installers.newTokenMessage'), confirmText: t('installers.newToken'), danger: true }))) return;
    try {
      await core.newInstallerToken(p.id);
      notify(t('installers.newTokenDone'), 'success');
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  async function remove(p: InstallerProfile) {
    if (!(await confirm({ title: t('installers.deleteTitle', { name: p.name }), message: t('installers.deleteMessage'), confirmText: t('common.delete'), danger: true }))) return;
    try {
      await core.deleteInstaller(p.id);
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  const tiles: { key: OS; label: string; icon: React.ReactNode; ready: boolean }[] = [
    { key: 'windows', label: 'Windows', icon: <WindowsTileLogo />, ready: true },
    { key: 'macos', label: 'macOS', icon: <AppleIcon />, ready: false },
    { key: 'linux', label: 'Linux', icon: <LinuxIcon />, ready: false },
  ];
  const release = page?.release ?? null;
  const msiReady = !!page?.msi && !!release?.manifest.wxs;

  return (
    <Card>
      <CardContent>
        <Typography variant="h6">{t('installers.title')}</Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>{t('installers.help')}</Typography>
        <Typography variant="subtitle2" gutterBottom>{t('installers.os')}</Typography>
        <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))', mb: 3 }}>
          {tiles.map((tile) => {
            const selected = tile.key === os;
            return (
              <Card key={tile.key} variant="outlined" sx={{ borderColor: selected ? 'primary.main' : 'divider', borderWidth: selected ? 2 : 1, opacity: tile.ready ? 1 : 0.55 }}>
                <CardActionArea disabled={!tile.ready} onClick={() => setOS(tile.key)} aria-pressed={selected} sx={{ height: '100%' }}>
                  <CardContent sx={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 1, '& svg': { fontSize: 36 } }}>
                    {tile.icon}
                    <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{tile.label}</Typography>
                    {!tile.ready && <Chip size="small" label={t('installers.planned')} />}
                  </CardContent>
                </CardActionArea>
              </Card>
            );
          })}
        </Box>

        {!page ? <CircularProgress /> : (
          <Stack spacing={2.5}>
            <Box>
              <Typography variant="subtitle2" gutterBottom>{t('installers.release')}</Typography>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ alignItems: { sm: 'center' } }}>
                <Typography variant="body2" sx={{ flex: 1 }}>
                  {release
                    ? t('installers.releaseInfo', { product: release.manifest.product, version: release.manifest.version, when: fmt.dateTime(release.uploaded_at), by: release.uploaded_by })
                    : t('installers.noRelease')}
                </Typography>
                <input ref={fileInput} type="file" accept=".zip" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) void upload(f); e.target.value = ''; }} />
                <Button variant="outlined" startIcon={uploading ? <CircularProgress size={16} /> : <UploadIcon />} disabled={uploading}
                  onClick={() => fileInput.current?.click()}>{t('installers.upload')}</Button>
              </Stack>
              <Typography variant="caption" color="text.secondary">{t('installers.releaseHelp')}</Typography>
              {release && !msiReady && <Alert severity="info" sx={{ mt: 1 }}>{t('installers.msiUnavailable')}</Alert>}
            </Box>

            <Box>
              <Stack direction="row" sx={{ alignItems: 'center', mb: 1 }}>
                <Typography variant="subtitle2" sx={{ flex: 1 }}>{t('installers.profiles')}</Typography>
                <Button variant="contained" onClick={() => setEditing('new')}>{t('installers.add')}</Button>
              </Stack>
              {page.profiles.length === 0 ? <Alert severity="info">{t('installers.none')}</Alert> : (
                <TableContainer>
                  <Table size="small">
                    <TableHead>
                      <TableRow>
                        <TableCell>{t('installers.name')}</TableCell>
                        <TableCell>{t('device.group')}</TableCell>
                        <TableCell>{t('installers.token')}</TableCell>
                        <TableCell>{t('installers.used')}</TableCell>
                        <TableCell />
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {page.profiles.map((p) => {
                        const expired = !!p.token_expires_at && new Date(p.token_expires_at) < new Date();
                        return (
                          <TableRow key={p.id} hover>
                            <TableCell>
                              <Typography variant="body2" sx={{ fontWeight: 600 }}>{p.name}</Typography>
                              <Typography variant="caption" color="text.secondary">{p.server_url}</Typography>
                            </TableCell>
                            <TableCell>{p.group_name || '–'}</TableCell>
                            <TableCell sx={{ whiteSpace: 'nowrap' }}>
                              <Typography component="span" variant="body2" sx={{ fontFamily: 'monospace' }}>…{p.token_hint}</Typography>{' '}
                              {p.revoked ? <Chip size="small" color="error" label={t('installers.revoked')} />
                                : expired ? <Chip size="small" color="warning" label={t('installers.expired')} />
                                  : p.token_expires_at ? <Chip size="small" variant="outlined" label={t('installers.expires', { date: fmt.date(p.token_expires_at) })} /> : null}
                            </TableCell>
                            <TableCell sx={{ whiteSpace: 'nowrap' }}>
                              {t('installers.uses', { count: p.uses })}{p.last_used_at ? ` · ${fmt.ago(p.last_used_at)}` : ''}
                            </TableCell>
                            <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                              <Button size="small" href={`/api/core/admin/installers/${p.id}/download?type=exe`} disabled={!release}>EXE</Button>
                              <Tooltip title={msiReady ? '' : t('installers.msiUnavailable')}>
                                <span><Button size="small" href={`/api/core/admin/installers/${p.id}/download?type=msi`} disabled={!msiReady}>MSI</Button></span>
                              </Tooltip>
                              <Tooltip title={t('installers.newToken')}><IconButton size="small" onClick={() => newToken(p)}><KeyIcon fontSize="small" /></IconButton></Tooltip>
                              <Tooltip title={t('common.edit')}><IconButton size="small" onClick={() => setEditing(p)}><EditIcon fontSize="small" /></IconButton></Tooltip>
                              <Tooltip title={t('common.delete')}><IconButton size="small" onClick={() => remove(p)}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                </TableContainer>
              )}
            </Box>

            {release && page.profiles.length > 0 && (
              <Alert severity="info" icon={false}>
                <Typography variant="subtitle2" gutterBottom>{t('installers.howTo')}</Typography>
                <Typography variant="body2">{t('installers.howToExe')}</Typography>
                <Typography variant="body2" sx={{ mt: 0.5 }}>{t('installers.howToMsi')}</Typography>
                <Box component="pre" sx={{ fontFamily: 'monospace', fontSize: 13, m: 0, mt: 0.5 }}>
                  msiexec /i {release.manifest.agent_exe.replace(/\.exe$/, '')}-&lt;name&gt;-{release.manifest.version}.msi /qn
                </Box>
              </Alert>
            )}
          </Stack>
        )}
      </CardContent>
      {editing && page && (
        <InstallerDialog profile={editing === 'new' ? null : editing} groups={groups} defaultURL={page.default_server_url}
          onClose={(changed) => { setEditing(null); if (changed) load(); }} />
      )}
    </Card>
  );
}

function InstallerDialog({ profile, groups, defaultURL, onClose }: {
  profile: InstallerProfile | null;
  groups: Group[];
  defaultURL: string;
  onClose: (changed: boolean) => void;
}) {
  const { t } = useTranslation();
  const notify = useNotify();
  const [form, setForm] = useState<InstallerInput>(() => ({
    name: profile?.name ?? '',
    server_url: profile?.server_url ?? defaultURL,
    group_id: profile?.group_id ?? null,
    token_expires_at: profile?.token_expires_at ?? null,
    revoked: profile?.revoked ?? false,
    options: profile?.options ?? { pin_length: 0, keep_pin: false, fps: 0, ca_pem: '' },
  }));
  const [trust, setTrust] = useState<'system' | 'ca'>(profile?.options.ca_pem ? 'ca' : 'system');
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof InstallerInput>(k: K, v: InstallerInput[K]) => setForm((f) => ({ ...f, [k]: v }));
  const setOpt = <K extends keyof InstallerInput['options']>(k: K, v: InstallerInput['options'][K]) =>
    setForm((f) => ({ ...f, options: { ...f.options, [k]: v } }));

  async function save() {
    setBusy(true);
    try {
      const body = { ...form, options: { ...form.options, ca_pem: trust === 'ca' ? form.options.ca_pem : '' } };
      await core.saveInstaller(profile?.id ?? null, body);
      onClose(true);
    } catch (e) {
      notify((e as Error).message, 'error');
      setBusy(false);
    }
  }

  return (
    <Dialog open onClose={() => onClose(false)} maxWidth="sm" fullWidth>
      <DialogTitle>{profile ? t('installers.edit', { name: profile.name }) : t('installers.add')}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <TextField label={t('installers.name')} value={form.name} onChange={(e) => set('name', e.target.value)} required autoFocus
            helperText={t('installers.nameHelp')} />
          <TextField label={t('installers.serverUrl')} value={form.server_url} onChange={(e) => set('server_url', e.target.value)}
            helperText={t('installers.serverUrlHelp')} />
          <TextField select label={t('device.group')} value={form.group_id == null ? '' : String(form.group_id)}
            onChange={(e) => set('group_id', e.target.value ? Number(e.target.value) : null)} helperText={t('installers.groupHelp')}>
            <MenuItem value=""><em>{t('device.noGroup')}</em></MenuItem>
            {groups.map((g) => <MenuItem key={g.id} value={String(g.id)}>{g.name}</MenuItem>)}
          </TextField>
          <TextField type="date" label={t('installers.tokenExpires')} value={form.token_expires_at ? form.token_expires_at.slice(0, 10) : ''}
            onChange={(e) => set('token_expires_at', e.target.value ? `${e.target.value}T23:59:59Z` : null)}
            helperText={t('installers.tokenExpiresHelp')} slotProps={{ inputLabel: { shrink: true } }} />
          {profile && (
            <FormControlLabel control={<Switch checked={form.revoked} onChange={(e) => set('revoked', e.target.checked)} />}
              label={t('installers.revokeToken')} />
          )}
          <Typography variant="subtitle2">{t('installers.agentSettings')}</Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField select label={t('installers.pinLength')} value={form.options.pin_length} sx={{ flex: 1 }}
              onChange={(e) => setOpt('pin_length', Number(e.target.value))}>
              <MenuItem value={0}>{t('installers.agentDefault')}</MenuItem>
              {[4, 5, 6, 7, 8].map((n) => <MenuItem key={n} value={n}>{t('installers.digits', { count: n })}</MenuItem>)}
            </TextField>
            <TextField type="number" label={t('installers.fps')} value={form.options.fps || ''} sx={{ flex: 1 }} placeholder={t('installers.agentDefault')}
              onChange={(e) => setOpt('fps', Math.max(0, Math.min(60, Number(e.target.value) || 0)))} slotProps={{ htmlInput: { min: 0, max: 60 } }} />
          </Stack>
          <FormControlLabel control={<Switch checked={form.options.keep_pin} onChange={(e) => setOpt('keep_pin', e.target.checked)} />}
            label={t('installers.keepPin')} />
          <Box>
            <Typography variant="subtitle2">{t('installers.trust')}</Typography>
            <RadioGroup value={trust} onChange={(e) => setTrust(e.target.value as 'system' | 'ca')}>
              <FormControlLabel value="system" control={<Radio size="small" />} label={t('installers.trustSystem')} />
              <FormControlLabel value="ca" control={<Radio size="small" />} label={t('installers.trustCA')} />
            </RadioGroup>
            {trust === 'ca' && (
              <TextField multiline minRows={4} fullWidth value={form.options.ca_pem} onChange={(e) => setOpt('ca_pem', e.target.value)}
                placeholder="-----BEGIN CERTIFICATE-----" helperText={t('installers.trustCAHelp')}
                slotProps={{ input: { sx: { fontFamily: 'monospace', fontSize: 12 } } }} />
            )}
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={() => onClose(false)}>{t('common.cancel')}</Button>
        <Button variant="contained" onClick={save} disabled={busy || !form.name.trim()}>{t('common.save')}</Button>
      </DialogActions>
    </Dialog>
  );
}
