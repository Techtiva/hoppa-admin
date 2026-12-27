'use client';
import { Box, Button, Card, CardContent, Stack, TextField, Typography } from '@mui/material';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { openViewer } from '@/lib/connect';
import { appName } from '@/lib/brand';
import { fmtId } from '@/lib/format';
import { useBrand } from './BrandProvider';
import { useNotify } from './Notify';

export default function QuickConnect({ nameFor }: { nameFor: (id: string) => string }) {
  const notify = useNotify();
  const brand = useBrand();
  const { t } = useTranslation();
  const [id, setId] = useState('');
  const [pin, setPin] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    const digits = id.replace(/\D/g, '');
    if (digits.length !== 9) return notify(t('common.deviceIdDigits'), 'error');
    setBusy(true);
    const err = await openViewer(digits, pin.trim(), nameFor(digits), t('connect.connecting'));
    setBusy(false);
    if (err) notify(err, 'error');
    else setPin('');
  }

  return (
    <Card>
      <CardContent>
        <Stack direction={{ xs: 'column', md: 'row' }} spacing={3} sx={{ alignItems: { md: 'center' } }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">{t('quickConnect.title')}</Typography>
            <Typography variant="body2" color="text.secondary">
              {t('quickConnect.hint', { app: appName(brand) })}
            </Typography>
          </Box>
          <Stack component="form" direction="row" spacing={1} onSubmit={submit} autoComplete="off" sx={{ flexWrap: 'wrap', rowGap: 1 }}>
            <TextField
              label={t('common.deviceId')} size="small" required value={id}
              onChange={(e) => setId(fmtId(e.target.value.replace(/\D/g, '').slice(0, 9)))}
              slotProps={{ htmlInput: { inputMode: 'numeric', style: { letterSpacing: 1, width: 130 } } }}
            />
            <TextField
              label={t('common.pin')} size="small" required value={pin}
              onChange={(e) => setPin(e.target.value.replace(/\D/g, '').slice(0, 8))}
              slotProps={{ htmlInput: { inputMode: 'numeric', style: { letterSpacing: 3, width: 70 } } }}
            />
            <Button type="submit" variant="contained" disabled={busy}>{t('common.connect')}</Button>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
