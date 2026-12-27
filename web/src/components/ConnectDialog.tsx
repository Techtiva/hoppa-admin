'use client';
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField } from '@mui/material';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { openViewer } from '@/lib/connect';
import { deviceName } from '@/lib/format';
import type { Device } from '@/lib/types';

interface Props {
  device: Device | null;
  initialPin?: string;
  onClose: (connected: boolean) => void;
}

export default function ConnectDialog({ device, initialPin = '', onClose }: Props) {
  const { t } = useTranslation();
  const [pin, setPin] = useState(initialPin);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!device) return;
    setBusy(true);
    const err = await openViewer(device.id, pin.trim(), deviceName(device), t('connect.connecting'));
    setBusy(false);
    if (err) {
      setError(err);
      return;
    }
    onClose(true);
  }

  return (
    <Dialog open={!!device} onClose={() => onClose(false)} maxWidth="xs" fullWidth>
      <form onSubmit={submit} autoComplete="off">
        <DialogTitle>{t('connect.title', { name: device ? deviceName(device) : '' })}</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus fullWidth required label={t('connect.pinLabel')} value={pin}
            onChange={(e) => setPin(e.target.value.replace(/\D/g, '').slice(0, 8))}
            slotProps={{ htmlInput: { inputMode: 'numeric', style: { fontSize: 28, letterSpacing: 10, textAlign: 'center' } } }}
            sx={{ mt: 1 }}
          />
          {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => onClose(false)}>{t('common.cancel')}</Button>
          <Button type="submit" variant="contained" disabled={busy || pin.length < 4}>{t('common.connect')}</Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
