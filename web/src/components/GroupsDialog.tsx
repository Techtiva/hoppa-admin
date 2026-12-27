'use client';
import {
  Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, List, ListItem, ListItemText, Stack,
  TextField, Tooltip, Typography,
} from '@mui/material';
import DeleteIcon from '@mui/icons-material/DeleteOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { Group } from '@/lib/types';
import { useMe } from './AppShell';
import { useConfirm, usePrompt } from './Dialogs';
import { useNotify } from './Notify';

export default function GroupsDialog({ open, groups, onClose, onChanged }: {
  open: boolean;
  groups: Group[];
  onClose: () => void;
  onChanged: () => void;
}) {
  const me = useMe();
  const notify = useNotify();
  const confirm = useConfirm();
  const prompt = usePrompt();
  const { t } = useTranslation();
  const [name, setName] = useState('');

  async function run(action: () => Promise<unknown>) {
    try {
      await action();
      onChanged();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  function add(e: FormEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    run(async () => {
      await core.createGroup(name.trim());
      setName('');
    });
  }

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('groups.title')}</DialogTitle>
      <DialogContent>
        {groups.length === 0 && <Typography color="text.secondary">{t('groups.none')}</Typography>}
        <List dense>
          {groups.map((g) => (
            <ListItem key={g.id} secondaryAction={
              <>
                <Tooltip title={t('groups.rename')}>
                  <IconButton onClick={async () => {
                    const n = await prompt({ title: t('groups.renameTitle'), label: t('groups.newName'), initial: g.name });
                    if (n) run(() => core.renameGroup(g.id, n));
                  }}><EditIcon fontSize="small" /></IconButton>
                </Tooltip>
                {me?.permissions.admin && (
                  <Tooltip title={t('common.delete')}>
                    <IconButton onClick={async () => {
                      if (await confirm({ title: t('groups.deleteTitle', { name: g.name }), message: t('groups.deleteMessage'), confirmText: t('common.delete'), danger: true })) {
                        run(() => core.deleteGroup(g.id));
                      }
                    }}><DeleteIcon fontSize="small" /></IconButton>
                  </Tooltip>
                )}
              </>
            }>
              <ListItemText primary={g.name} secondary={t('groups.devices', { count: g.devices })} />
            </ListItem>
          ))}
        </List>
        <Stack component="form" direction="row" spacing={1} onSubmit={add} sx={{ mt: 1 }}>
          <TextField size="small" fullWidth label={t('groups.newGroup')} value={name} onChange={(e) => setName(e.target.value)}
            slotProps={{ htmlInput: { maxLength: 128 } }} />
          <Button type="submit" variant="contained" sx={{ whiteSpace: 'nowrap', flexShrink: 0 }}>{t('common.add')}</Button>
        </Stack>
      </DialogContent>
      <DialogActions><Button onClick={onClose}>{t('common.close')}</Button></DialogActions>
    </Dialog>
  );
}
