'use client';
import {
  Alert, Autocomplete, Box, Button, Card, Checkbox, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel,
  FormGroup, FormLabel, InputAdornment, Stack, Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField,
  Tooltip, Typography,
} from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { AccountInput, Group, LoginMethod, LoginMethods, Role, RoleRef, UserRow } from '@/lib/types';
import { useMe } from '../AppShell';
import { useConfirm } from '../Dialogs';
import { useFormat } from '../I18nProvider';
import { useNotify } from '../Notify';
import UserStatus from '../UserStatus';
import GroupPicker from './GroupPicker';

const methods: { key: LoginMethod; label: string }[] = [
  { key: 'local', label: 'authMethod.password' },
  { key: 'ldap', label: 'authMethod.ldap' },
  { key: 'saml', label: 'authMethod.saml' },
  { key: 'oidc', label: 'authMethod.oidc' },
];

/** Which methods are switched on in Administration > Sign-in. */
function enabledMethods(m: LoginMethods | null): Record<LoginMethod, boolean> {
  return { local: !!m?.password, ldap: !!m?.ldap.enabled, saml: !!m?.saml.enabled, oidc: !!m?.oidc.length };
}

function RoleChips({ roles }: { roles: RoleRef[] }) {
  const { t } = useTranslation();
  if (!roles.length) return <>–</>;
  const names = [...new Set(roles.map((r) => r.name))];
  return (
    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5 }}>
      {names.map((n) => {
        const sources = roles.filter((r) => r.name === n).map((r) => t(`adminUsers.source.${r.source}`));
        return <Tooltip key={n} title={sources.join(', ')}><Chip size="small" label={n} /></Tooltip>;
      })}
    </Box>
  );
}

export default function AdminUsers({ users, roles, groups, onChanged }: {
  users: UserRow[];
  roles: Role[];
  groups: Group[];
  onChanged: () => void;
}) {
  const me = useMe();
  const { t } = useTranslation();
  const fmt = useFormat();
  const [query, setQuery] = useState('');
  const [editing, setEditing] = useState<UserRow | 'new' | null>(null);
  const [signIn, setSignIn] = useState<LoginMethods | null>(null);

  useEffect(() => {
    core.authMethods().then(setSignIn, () => {});
  }, []);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return users.filter((u) => !q || [u.name, u.email, u.username, u.role_name].some((v) => v.toLowerCase().includes(q)));
  }, [users, query]);

  return (
    <Card>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ p: 2, alignItems: { sm: 'center' } }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="h6">{t('adminUsers.title')}</Typography>
          <Typography variant="body2" color="text.secondary">{t('adminUsers.help')}</Typography>
        </Box>
        <TextField size="small" placeholder={t('adminUsers.filter')} value={query} onChange={(e) => setQuery(e.target.value)}
          slotProps={{ input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> } }} />
        <Button variant="contained" onClick={() => setEditing('new')}>{t('adminUsers.add')}</Button>
      </Stack>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>{t('addressBook.name')}</TableCell>
              <TableCell>{t('adminUsers.roles')}</TableCell>
              <TableCell>{t('adminUsers.methods')}</TableCell>
              <TableCell>{t('sessions.statusLabel')}</TableCell>
              <TableCell>{t('users.lastLogin')}</TableCell>
              <TableCell />
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((u) => (
              <TableRow key={u.id} hover>
                <TableCell>
                  <Typography variant="body2" sx={{ fontWeight: 600 }}>{u.name || u.email}{u.id === me?.id && ` ${t('adminUsers.you')}`}</Typography>
                  <Typography variant="caption" color="text.secondary">{[u.username, u.email].filter(Boolean).join(' · ')}</Typography>
                </TableCell>
                <TableCell><RoleChips roles={u.roles} /></TableCell>
                <TableCell>
                  <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5 }}>
                    {u.login_methods.map((m) => <Chip key={m} size="small" variant="outlined" label={t(methods.find((x) => x.key === m)?.label ?? m)} />)}
                    {u.ldap_synced && <Chip size="small" color="info" variant="outlined" label={t('adminUsers.synced')} />}
                    {u.ldap_missing_since && (
                      <Tooltip title={fmt.dateTime(u.ldap_missing_since)}>
                        <Chip size="small" color="warning" variant="outlined" label={t('adminUsers.notInDirectory', { ago: fmt.ago(u.ldap_missing_since) })} />
                      </Tooltip>
                    )}
                  </Box>
                </TableCell>
                <TableCell><UserStatus u={u} /></TableCell>
                <TableCell sx={{ whiteSpace: 'nowrap' }}>{u.last_login ? fmt.ago(u.last_login) : '–'}</TableCell>
                <TableCell align="right"><Button size="small" onClick={() => setEditing(u)}>{t('adminUsers.change')}</Button></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      {editing && (
        <UserDialog key={editing === 'new' ? 'new' : editing.id} user={editing === 'new' ? null : editing} self={editing !== 'new' && editing.id === me?.id}
          roles={roles} groups={groups} enabled={enabledMethods(signIn)}
          onClose={(changed) => { setEditing(null); if (changed) onChanged(); }} />
      )}
    </Card>
  );
}

/** Add (user null) or edit an account. */
function UserDialog({ user, self, roles, groups, enabled, onClose }: {
  user: UserRow | null;
  self: boolean;
  roles: Role[];
  groups: Group[];
  enabled: Record<LoginMethod, boolean>;
  onClose: (changed: boolean) => void;
}) {
  const notify = useNotify();
  const confirm = useConfirm();
  const { t } = useTranslation();
  const [form, setForm] = useState<AccountInput>(() => ({
    username: user?.username ?? '',
    name: user?.name ?? '',
    email: user?.email ?? '',
    login_methods: user?.login_methods ?? ['local'],
    password: '',
    roles: (user?.roles ?? []).filter((r) => r.source === 'manual').map((r) => r.id),
    device_groups: user?.device_groups ?? [],
    disabled: user?.disabled ?? false,
  }));
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof AccountInput>(k: K, v: AccountInput[K]) => setForm((f) => ({ ...f, [k]: v }));
  const synced = !!user?.ldap_synced;
  const local = form.login_methods.includes('local');
  const fromGroups = (user?.roles ?? []).filter((r) => r.source !== 'manual');

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      if (user) await core.updateUser(user.id, form);
      else await core.createUser(form);
      notify(t(user ? 'adminUsers.saved' : 'adminUsers.added', { name: form.name }), 'success');
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
      setBusy(false);
    }
  }

  async function remove() {
    if (!user) return;
    const ok = await confirm({
      title: t('adminUsers.deleteTitle', { name: user.name || user.email }),
      message: t(synced ? 'adminUsers.deleteMessageSynced' : 'adminUsers.deleteMessage'),
      confirmText: t('common.delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await core.deleteUser(user.id);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  return (
    <Dialog open onClose={() => onClose(false)} maxWidth="sm" fullWidth>
      <form onSubmit={save}>
        <DialogTitle>{user ? user.name || user.email : t('adminUsers.add')}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            {synced && <Alert severity="info">{t('adminUsers.syncedHelp')}</Alert>}
            <TextField label={t('login.username')} value={form.username} onChange={(e) => set('username', e.target.value)} required
              disabled={synced} helperText={t('setup.usernameHelp')} autoComplete="off" autoFocus={!user} />
            <TextField label={t('adminUsers.displayName')} value={form.name} onChange={(e) => set('name', e.target.value)} required disabled={synced} />
            <TextField label={t('profile.email')} type="email" value={form.email} onChange={(e) => set('email', e.target.value)} required disabled={synced}
              helperText={t('adminUsers.emailHelp')} />
            <Box>
              <FormLabel component="legend" sx={{ fontSize: 14 }}>{t('adminUsers.methods')}</FormLabel>
              <FormGroup row>
                {methods.map((m) => {
                  const checked = form.login_methods.includes(m.key);
                  // A method that is switched off cannot be chosen; one the account already has can still be removed.
                  const off = !enabled[m.key] && !checked;
                  return (
                    <Tooltip key={m.key} title={off ? t('adminUsers.methodOff') : ''}>
                      <FormControlLabel disabled={off} label={t(m.label)}
                        control={<Checkbox checked={checked} onChange={(e) => set('login_methods',
                          e.target.checked ? [...form.login_methods, m.key] : form.login_methods.filter((x) => x !== m.key))} />} />
                    </Tooltip>
                  );
                })}
              </FormGroup>
              <Typography variant="caption" color="text.secondary">{t('adminUsers.methodsHelp')}</Typography>
            </Box>
            {local && (
              <TextField label={user?.has_password ? t('adminUsers.newPassword') : t('login.password')} type="password" value={form.password}
                onChange={(e) => set('password', e.target.value)} required={!user?.has_password} autoComplete="new-password"
                helperText={user?.has_password ? t('adminUsers.newPasswordHelp') : t('setup.passwordHelp')} />
            )}
            <Autocomplete multiple options={roles} value={roles.filter((r) => form.roles.includes(r.id))}
              getOptionLabel={(r) => r.name} isOptionEqualToValue={(a, b) => a.id === b.id}
              onChange={(_, v) => set('roles', v.map((r) => r.id))}
              renderValue={(v, getItemProps) => v.map((r, i) => <Chip size="small" label={r.name} {...getItemProps({ index: i })} key={r.id} />)}
              renderInput={(params) => <TextField {...params} label={t('adminUsers.roles')} helperText={t('adminUsers.rolesHelp')} />} />
            {fromGroups.length > 0 && (
              <Box>
                <Typography variant="caption" color="text.secondary">{t('adminUsers.rolesFromGroups')}</Typography>
                <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5, mt: 0.5 }}>
                  {fromGroups.map((r) => <Chip key={`${r.id}-${r.source}`} size="small" variant="outlined"
                    label={`${r.name} · ${t(`adminUsers.source.${r.source}`)}`} />)}
                </Box>
              </Box>
            )}
            <GroupPicker groups={groups} value={form.device_groups} onChange={(v) => set('device_groups', v)} label={t('adminUsers.extraGroups')}
              helperText={t('adminUsers.extraGroupsHelp')} />
            {user && (
              <FormControlLabel disabled={self} control={<Switch checked={form.disabled} onChange={(e) => set('disabled', e.target.checked)} />}
                label={t('adminUsers.disabledLabel')} />
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          {user && !self && <Button color="error" onClick={remove} sx={{ mr: 'auto' }}>{t('common.delete')}</Button>}
          <Button onClick={() => onClose(false)}>{t('common.cancel')}</Button>
          <Button type="submit" variant="contained" disabled={busy}>{user ? t('common.save') : t('common.add')}</Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
