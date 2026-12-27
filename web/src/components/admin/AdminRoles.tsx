'use client';
import {
  Box, Button, Card, Checkbox, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, FormGroup,
  Stack, Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Typography,
} from '@mui/material';
import type { TFunction } from 'i18next';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { Group, Role } from '@/lib/types';
import { useMe } from '../AppShell';
import { useConfirm } from '../Dialogs';
import { useNotify } from '../Notify';
import GroupPicker from './GroupPicker';

const empty: Role = {
  id: 0, key: '', name: '', idp_groups: '', is_admin: false, all_devices: false, can_connect: true,
  can_reveal_pin: false, can_edit_devices: false, can_view_all_sessions: false, can_use_ai: false, can_ai_screenshot: false, device_groups: [],
  users: 0,
};

function access(r: Role, groups: Group[], t: TFunction): string {
  if (r.is_admin || r.all_devices) return t('notices.allClients');
  const names = groups.filter((g) => r.device_groups.includes(g.id)).map((g) => g.name);
  return names.length ? names.join(', ') : t('roles.noClients');
}

function permissions(r: Role, aiEnabled: boolean, aiScreenshots: boolean, t: TFunction): string[] {
  if (r.is_admin) return [t('roles.summary.all')];
  return [
    r.can_connect && t('roles.summary.connect'),
    r.can_reveal_pin && t('roles.summary.revealPin'),
    r.can_edit_devices && t('roles.summary.editDevices'),
    r.can_view_all_sessions && t('roles.summary.allSessions'),
    aiEnabled && r.can_use_ai && t('roles.summary.ai'),
    aiScreenshots && r.can_use_ai && r.can_ai_screenshot && t('roles.summary.aiScreenshots'),
  ].filter(Boolean) as string[];
}

export default function AdminRoles({ roles, groups, onChanged }: { roles: Role[]; groups: Group[]; onChanged: () => void }) {
  const me = useMe();
  const aiEnabled = !!me?.ai_enabled;
  const aiScreenshots = !!me?.ai_screenshots;
  const { t } = useTranslation();
  const [editing, setEditing] = useState<Role | null>(null);
  return (
    <Card>
      <Stack direction="row" sx={{ p: 2, alignItems: 'center' }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="h6">{t('admin.roles')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {t('roles.help')}
          </Typography>
        </Box>
        <Button variant="contained" onClick={() => setEditing({ ...empty })}>{t('roles.new')}</Button>
      </Stack>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>{t('users.role')}</TableCell>
              <TableCell>{t('roles.idpGroups')}</TableCell>
              <TableCell>{t('roles.permissions')}</TableCell>
              <TableCell>{t('roles.clients')}</TableCell>
              <TableCell align="right">{t('users.title')}</TableCell>
              <TableCell />
            </TableRow>
          </TableHead>
          <TableBody>
            {roles.map((r) => (
              <TableRow key={r.id} hover>
                <TableCell sx={{ fontWeight: 600 }}>
                  {r.name} {r.is_admin && <Chip size="small" color="primary" label="admin" sx={{ ml: 1 }} />}
                </TableCell>
                <TableCell sx={{ fontFamily: 'monospace', fontSize: 13 }}>{r.idp_groups || '–'}</TableCell>
                <TableCell>{permissions(r, aiEnabled, aiScreenshots, t).join(', ') || t('roles.summary.readOnly')}</TableCell>
                <TableCell>{access(r, groups, t)}</TableCell>
                <TableCell align="right">{r.users}</TableCell>
                <TableCell align="right"><Button size="small" onClick={() => setEditing({ ...r })}>{t('common.edit')}</Button></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      {editing && (
        <RoleDialog role={editing} groups={groups} onClose={(changed) => { setEditing(null); if (changed) onChanged(); }} />
      )}
    </Card>
  );
}

function RoleDialog({ role, groups, onClose }: { role: Role; groups: Group[]; onClose: (changed: boolean) => void }) {
  const me = useMe();
  const aiEnabled = !!me?.ai_enabled;
  const aiScreenshots = !!me?.ai_screenshots;
  const notify = useNotify();
  const confirm = useConfirm();
  const { t } = useTranslation();
  const [r, setR] = useState<Role>(role);
  const set = <K extends keyof Role>(k: K, v: Role[K]) => setR((cur) => ({ ...cur, [k]: v }));

  async function save(e: FormEvent) {
    e.preventDefault();
    try {
      await core.saveRole(r);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  async function remove() {
    const ok = await confirm({
      title: t('roles.deleteTitle', { name: role.name }),
      message: t('roles.deleteMessage', { count: role.users }),
      confirmText: t('common.delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await core.deleteRole(role.id);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  return (
    <Dialog open onClose={() => onClose(false)} maxWidth="sm" fullWidth>
      <form onSubmit={save}>
        <DialogTitle>{role.id ? t('roles.editTitle', { name: role.name }) : t('roles.new')}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField label={t('addressBook.name')} required value={r.name} onChange={(e) => set('name', e.target.value)} />
            <TextField label={t('roles.idpGroups')} value={r.idp_groups} onChange={(e) => set('idp_groups', e.target.value)}
              helperText={t('roles.idpGroupsHelp')} />
            <FormControlLabel control={<Switch checked={r.is_admin} onChange={(e) => set('is_admin', e.target.checked)} />}
              label={t('roles.isAdmin')} />
            {!r.is_admin && (
              <>
                <FormGroup>
                  <FormControlLabel control={<Checkbox checked={r.can_connect} onChange={(e) => set('can_connect', e.target.checked)} />} label={t('roles.canConnect')} />
                  <FormControlLabel control={<Checkbox checked={r.can_reveal_pin} onChange={(e) => set('can_reveal_pin', e.target.checked)} />} label={t('roles.canRevealPin')} />
                  <FormControlLabel control={<Checkbox checked={r.can_edit_devices} onChange={(e) => set('can_edit_devices', e.target.checked)} />} label={t('roles.canEditDevices')} />
                  <FormControlLabel control={<Checkbox checked={r.can_view_all_sessions} onChange={(e) => set('can_view_all_sessions', e.target.checked)} />} label={t('roles.canViewAllSessions')} />
                  {aiEnabled && (
                    <FormControlLabel control={<Checkbox checked={r.can_use_ai} onChange={(e) => set('can_use_ai', e.target.checked)} />} label={t('roles.canUseAi')} />
                  )}
                  {aiEnabled && aiScreenshots && (
                    <FormControlLabel sx={{ ml: 3 }} disabled={!r.can_use_ai}
                      control={<Checkbox checked={r.can_use_ai && r.can_ai_screenshot} onChange={(e) => set('can_ai_screenshot', e.target.checked)} />}
                      label={t('roles.canAiScreenshot')} />
                  )}
                </FormGroup>
                <FormControlLabel control={<Switch checked={r.all_devices} onChange={(e) => set('all_devices', e.target.checked)} />}
                  label={t('roles.allDevices')} />
                {!r.all_devices && (
                  <GroupPicker groups={groups} value={r.device_groups} onChange={(v) => set('device_groups', v)}
                    label={t('roles.groups')} helperText={t('roles.groupsHelp')} />
                )}
              </>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          {role.id > 0 && <Button color="error" onClick={remove} sx={{ mr: 'auto' }}>{t('common.delete')}</Button>}
          <Button onClick={() => onClose(false)}>{t('common.cancel')}</Button>
          <Button type="submit" variant="contained">{t('common.save')}</Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
