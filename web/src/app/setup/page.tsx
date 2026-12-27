'use client';
import { Alert, Box, Button, Card, CardContent, Stack, TextField, Typography } from '@mui/material';
import { useEffect, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import Logo from '@/components/Logo';
import ThemeToggle from '@/components/ThemeToggle';
import { core } from '@/lib/api';

/**
 * First run: the admin/admin setup account creates the first real
 * administrator here. That deletes the setup account and signs it out.
 */
export default function SetupPage() {
  const { t } = useTranslation();
  const [form, setForm] = useState({ username: '', name: '', email: '', password: '', confirm: '' });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));

  useEffect(() => {
    core.me().then((me) => { if (!me.setup) window.location.replace('/'); }, () => {});
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (form.password !== form.confirm) {
      setError(t('setup.mismatch'));
      return;
    }
    setBusy(true);
    setError('');
    try {
      await core.setup({ username: form.username, name: form.name, email: form.email, password: form.password });
      window.location.replace('/login?created=1');
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }

  return (
    <Box sx={{ minHeight: '100vh', display: 'grid', placeItems: 'center', p: 2, bgcolor: 'background.default' }}>
      <Box sx={{ position: 'fixed', top: 12, right: 12 }}><ThemeToggle /></Box>
      <Card sx={{ width: '100%', maxWidth: 480, borderTop: 4, borderTopColor: 'primary.main' }}>
        <CardContent sx={{ p: 4 }}>
          <Stack component="form" spacing={2} onSubmit={submit}>
            <Box sx={{ alignSelf: 'center' }}><Logo height={44} /></Box>
            <Typography variant="h5">{t('setup.title')}</Typography>
            <Typography color="text.secondary">{t('setup.intro')}</Typography>
            {error && <Alert severity="error">{error}</Alert>}
            <TextField label={t('login.username')} value={form.username} onChange={set('username')} required autoFocus
              helperText={t('setup.usernameHelp')} autoComplete="username" />
            <TextField label={t('addressBook.name')} value={form.name} onChange={set('name')} required />
            <TextField label={t('profile.email')} type="email" value={form.email} onChange={set('email')} required />
            <TextField label={t('login.password')} type="password" value={form.password} onChange={set('password')} required
              helperText={t('setup.passwordHelp')} autoComplete="new-password" />
            <TextField label={t('setup.confirm')} type="password" value={form.confirm} onChange={set('confirm')} required
              autoComplete="new-password" />
            <Button type="submit" variant="contained" size="large" disabled={busy}>{t('setup.create')}</Button>
          </Stack>
        </CardContent>
      </Card>
    </Box>
  );
}
