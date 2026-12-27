'use client';
import { Alert, Box, Button, Card, CardContent, CircularProgress, Divider, Stack, Tab, Tabs, TextField, Typography } from '@mui/material';
import { signIn } from 'next-auth/react';
import { useSearchParams } from 'next/navigation';
import { Suspense, useEffect, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { useBrand } from '@/components/BrandProvider';
import Logo from '@/components/Logo';
import ThemeToggle from '@/components/ThemeToggle';
import { core } from '@/lib/api';
import { brandName } from '@/lib/brand';
import type { LoginMethods } from '@/lib/types';

// Errors the SAML and OIDC flows send back in ?error=.
const errorCodes = ['denied', 'disabled', 'graph', 'noaccount'];

function MicrosoftLogo() {
  return (
    <svg width="18" height="18" viewBox="0 0 21 21" aria-hidden="true">
      <rect x="1" y="1" width="9" height="9" fill="#f25022" />
      <rect x="11" y="1" width="9" height="9" fill="#7fba00" />
      <rect x="1" y="11" width="9" height="9" fill="#00a4ef" />
      <rect x="11" y="11" width="9" height="9" fill="#ffb900" />
    </svg>
  );
}

export default function LoginPage() {
  return (
    <Suspense>
      <Login />
    </Suspense>
  );
}

/** Username and password, for a local account or the directory (LDAP). */
function PasswordForm({ kind, submitLabel }: { kind: 'password' | 'ldap'; submitLabel: string }) {
  const { t } = useTranslation();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const r = kind === 'ldap' ? await core.ldapLogin(username, password) : await core.passwordLogin(username, password);
      window.location.replace(r.setup ? '/setup' : '/');
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }

  return (
    <Stack component="form" spacing={1.5} onSubmit={submit} sx={{ width: '100%', textAlign: 'left' }}>
      {error && <Alert severity="error">{error}</Alert>}
      <TextField label={t('login.username')} value={username} onChange={(e) => setUsername(e.target.value)} autoFocus
        autoComplete="username" required fullWidth />
      <TextField label={t('login.password')} type="password" value={password} onChange={(e) => setPassword(e.target.value)}
        autoComplete="current-password" required fullWidth />
      <Button type="submit" variant="contained" size="large" disabled={busy}>{submitLabel}</Button>
    </Stack>
  );
}

function Login() {
  const brand = useBrand();
  const { t } = useTranslation();
  const [methods, setMethods] = useState<LoginMethods | null>(null);
  const [failed, setFailed] = useState(false);
  const [tab, setTab] = useState<'password' | 'ldap'>('password');
  const params = useSearchParams();
  const code = params.get('error');
  const created = params.get('created') === '1';
  const error = !code ? '' : t(errorCodes.includes(code) ? `login.error.${code}` : 'login.error.failed', { product: brandName(brand) });

  useEffect(() => {
    // Already signed in? Then go straight to the console.
    fetch('/api/core/me', { cache: 'no-store' }).then((r) => { if (r.ok) window.location.replace('/'); }, () => {});
    core.authMethods().then(setMethods, () => setFailed(true));
  }, []);

  const forms = methods ? ([methods.password && 'password', methods.ldap.enabled && 'ldap'].filter(Boolean) as ('password' | 'ldap')[]) : [];
  const active = forms.includes(tab) ? tab : forms[0];
  const ldapLabel = methods?.ldap.label || t('login.directory');
  const buttons = methods ? methods.oidc.length + (methods.saml.enabled ? 1 : 0) : 0;

  return (
    <Box sx={{ minHeight: '100vh', display: 'grid', placeItems: 'center', p: 2, bgcolor: 'background.default' }}>
      <Box sx={{ position: 'fixed', top: 12, right: 12 }}><ThemeToggle /></Box>
      <Card sx={{ width: '100%', maxWidth: 420, borderTop: 4, borderTopColor: 'primary.main' }}>
        <CardContent sx={{ p: 4 }}>
          <Stack spacing={3} sx={{ alignItems: 'center', textAlign: 'center' }}>
            {brand.orgLogo && (
              // eslint-disable-next-line @next/next/no-img-element
              <img src={`/brand/${brand.orgLogo}`} alt={brand.organization} width={96} height={96} />
            )}
            <Stack spacing={1.5} sx={{ alignItems: 'center' }}>
              <Logo height={52} />
              <Typography color="text.secondary">{t('login.subtitle')}</Typography>
            </Stack>
            {error && <Alert severity="error" sx={{ textAlign: 'left', width: '100%' }}>{error}</Alert>}
            {created && <Alert severity="success" sx={{ textAlign: 'left', width: '100%' }}>{t('setup.done')}</Alert>}
            {methods?.setup && <Alert severity="info" sx={{ textAlign: 'left', width: '100%' }}>{t('login.setupHint')}</Alert>}
            {!methods && !failed && <CircularProgress />}
            {failed && <Alert severity="error" sx={{ width: '100%' }}>{t('login.unavailable')}</Alert>}
            {methods && (
              <Stack spacing={2} sx={{ width: '100%' }}>
                {forms.length > 1 && (
                  <Tabs value={active} onChange={(_, v: 'password' | 'ldap') => setTab(v)} variant="fullWidth">
                    <Tab value="password" label={t('login.localAccount')} />
                    <Tab value="ldap" label={ldapLabel} />
                  </Tabs>
                )}
                {active && (
                  <PasswordForm key={active} kind={active}
                    submitLabel={active === 'ldap' && forms.length === 1 ? t('login.signInWith', { method: ldapLabel }) : t('login.signIn')} />
                )}
                {forms.length > 0 && buttons > 0 && <Divider>{t('login.or')}</Divider>}
                {methods.oidc.map((p, i) => (
                  <Button key={p.id} variant={forms.length === 0 && i === 0 ? 'contained' : 'outlined'} size="large"
                    startIcon={p.type === 'entra' ? <MicrosoftLogo /> : undefined}
                    onClick={() => signIn(p.id, { callbackUrl: '/auth/complete' })}>
                    {t('login.signInWith', { method: p.name })}
                  </Button>
                ))}
                {methods.saml.enabled && (
                  <Button variant={forms.length === 0 && methods.oidc.length === 0 ? 'contained' : 'outlined'} size="large" href="/saml/login">
                    {t('login.signInWith', { method: methods.saml.label || t('login.saml') })}
                  </Button>
                )}
                {forms.length === 0 && buttons === 0 && <Alert severity="warning">{t('login.noMethods')}</Alert>}
              </Stack>
            )}
          </Stack>
        </CardContent>
      </Card>
    </Box>
  );
}
