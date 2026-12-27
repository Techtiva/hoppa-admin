'use client';
import {
  Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField, Typography,
} from '@mui/material';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import { deviceName, fmtId } from '@/lib/format';
import type { Device, Group } from '@/lib/types';
import { useMe } from './AppShell';
import { useConfirm } from './Dialogs';
import { useFormat } from './I18nProvider';
import { useNotify } from './Notify';

interface Props {
  device: Device | null;
  groups: Group[];
  onClose: (changed: boolean) => void;
}

export default function EditDeviceDialog({ device, groups, onClose }: Props) {
  return (
    <Dialog open={!!device} onClose={() => onClose(false)} maxWidth="sm" fullWidth>
      {/* Keyed so the form state starts from the selected device each time. */}
      {device && <EditForm key={device.id} device={device} groups={groups} onClose={onClose} />}
    </Dialog>
  );
}

function EditForm({ device, groups, onClose }: Props & { device: Device }) {
  const me = useMe();
  const notify = useNotify();
  const confirm = useConfirm();
  const { t } = useTranslation();
  const fmt = useFormat();
  const [alias, setAlias] = useState(device.alias);
  const [notes, setNotes] = useState(device.notes);
  const [group, setGroup] = useState(device.group_id == null ? '' : String(device.group_id));

  async function save(e: FormEvent) {
    e.preventDefault();
    try {
      if (me?.permissions.edit_devices) await core.updateDevice(device.id, { alias, notes });
      const groupId = group ? Number(group) : null;
      if (me?.permissions.admin && groupId !== device.group_id) await core.setDeviceGroup(device.id, groupId);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  async function revokeCert() {
    const ok = await confirm({
      title: t('device.certRevokeTitle', { name: deviceName(device) }),
      message: t('device.certRevokeMessage'),
      confirmText: t('device.certRevoke'),
      danger: true,
    });
    if (!ok) return;
    try {
      await core.revokeDeviceCert(device.id);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  async function remove() {
    const ok = await confirm({
      title: t('device.deleteTitle', { name: deviceName(device) }),
      message: t('device.deleteMessage', { name: deviceName(device), id: fmtId(device.id) }),
      confirmText: t('common.delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await core.deleteDevice(device.id);
      onClose(true);
    } catch (err) {
      notify((err as Error).message, 'error');
    }
  }

  return (
    <form onSubmit={save}>
      <DialogTitle>{t('device.editTitle')}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <TextField label={t('device.alias')} value={alias} placeholder={device.hostname} disabled={!me?.permissions.edit_devices}
            onChange={(e) => setAlias(e.target.value)} slotProps={{ htmlInput: { maxLength: 255 } }}
            helperText={t('device.aliasHelp')} />
          <TextField select label={t('device.group')} value={group} onChange={(e) => setGroup(e.target.value)}
            disabled={!me?.permissions.admin} helperText={me?.permissions.admin ? undefined : t('device.groupAdminOnly')}>
            <MenuItem value=""><em>{t('device.noGroup')}</em></MenuItem>
            {groups.map((g) => <MenuItem key={g.id} value={String(g.id)}>{g.name}</MenuItem>)}
          </TextField>
          <TextField label={t('device.notes')} value={notes} multiline minRows={3} disabled={!me?.permissions.edit_devices}
            onChange={(e) => setNotes(e.target.value)} slotProps={{ htmlInput: { maxLength: 2000 } }} />
          <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
            {t('device.facts', { id: fmtId(device.id), host: device.hostname, version: device.version || '?', date: fmt.date(device.created_at) })}
          </Typography>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <Typography variant="body2" color="text.secondary" sx={{ flex: 1 }}>
              {device.cert_expires ? t('device.certValid', { date: fmt.date(device.cert_expires) }) : t('device.certNone')}
            </Typography>
            {me?.permissions.admin && device.cert_expires && <Button size="small" color="warning" onClick={revokeCert}>{t('device.certRevoke')}</Button>}
          </Stack>
        </Stack>
      </DialogContent>
      <DialogActions>
        {me?.permissions.admin && <Button color="error" onClick={remove} sx={{ mr: 'auto' }}>{t('common.delete')}</Button>}
        <Button onClick={() => onClose(false)}>{t('common.cancel')}</Button>
        <Button type="submit" variant="contained">{t('common.save')}</Button>
      </DialogActions>
    </form>
  );
}
