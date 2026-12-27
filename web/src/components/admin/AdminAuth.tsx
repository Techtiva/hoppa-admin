'use client';
import {
  Alert, Box, Button, Card, CardActionArea, CardContent, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle,
  FormControlLabel, IconButton, InputAdornment, List, ListItem, ListItemIcon, ListItemText, MenuItem, Stack, Switch,
  Table, TableBody, TableCell, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import CheckIcon from '@mui/icons-material/CheckCircleOutlined';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import DeleteIcon from '@mui/icons-material/DeleteOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import ErrorIcon from '@mui/icons-material/ErrorOutlined';
import OidcIcon from '@mui/icons-material/KeyOutlined';
import LdapIcon from '@mui/icons-material/AccountTreeOutlined';
import LocalIcon from '@mui/icons-material/LockOutlined';
import SamlIcon from '@mui/icons-material/BadgeOutlined';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type {
  AuthSettings, AuthSettingsPage, LdapSettings, LdapSync, LdapSyncPreview, LdapSyncStatus, LdapTestResult, LoginMethod, MatchAttribute,
  OidcProviderSettings, SamlSettings, SamlTestResult,
} from '@/lib/types';
import { useFormat } from '../I18nProvider';
import { useConfirm } from '../Dialogs';
import { useNotify } from '../Notify';

function Section({ title, help, enabled, onToggle, children }: {
  title: string;
  help: string;
  enabled: boolean;
  onToggle: (on: boolean) => void;
  children?: ReactNode;
}) {
  return (
    <Card>
      <CardContent>
        <Stack direction="row" sx={{ alignItems: 'flex-start', gap: 2 }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">{title}</Typography>
            <Typography variant="body2" color="text.secondary">{help}</Typography>
          </Box>
          <Switch checked={enabled} onChange={(e) => onToggle(e.target.checked)} slotProps={{ input: { 'aria-label': title } }} />
        </Stack>
        {children && <Box sx={{ mt: 2 }}>{children}</Box>}
      </CardContent>
    </Card>
  );
}

function Copyable({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation();
  return (
    <TextField label={label} value={value} size="small" fullWidth slotProps={{
      input: {
        readOnly: true,
        sx: { fontFamily: 'monospace', fontSize: 13 },
        endAdornment: (
          <InputAdornment position="end">
            <Tooltip title={t('adminAuth.copy')}>
              <IconButton size="small" onClick={() => navigator.clipboard.writeText(value)}><ContentCopyIcon fontSize="small" /></IconButton>
            </Tooltip>
          </InputAdornment>
        ),
      },
    }} />
  );
}

/** A secret field: shows that a value is stored, and keeps it when left empty. */
function SecretField({ label, isSet, value, onChange }: { label: string; isSet: boolean; value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation();
  // The label must stay raised, or MUI hides the placeholder that shows the saved value.
  const masked = isSet && !value;
  return (
    <TextField label={label} type="password" size="small" fullWidth value={value} onChange={(e) => onChange(e.target.value)}
      placeholder={isSet ? '••••••••••••••••••••' : ''} autoComplete="new-password"
      helperText={!isSet ? t('adminAuth.secretNone') : value ? t('adminAuth.secretReplace') : t('adminAuth.secretKeep')}
      sx={masked ? { '& input::placeholder': { opacity: 1, color: 'text.primary', letterSpacing: 1 } } : undefined}
      slotProps={{
        inputLabel: isSet ? { shrink: true } : undefined,
        input: {
          endAdornment: isSet ? (
            <InputAdornment position="end"><Chip size="small" color="success" variant="outlined" label={t('adminAuth.secretSavedChip')} /></InputAdornment>
          ) : undefined,
        },
      }} />
  );
}

/** Which Hoppa account a SAML/OIDC sign-in lets in: attribute plus the claim it is compared with. */
function MatchBlock({ attr, claim, claimLabel, claimPlaceholder, help, onChange }: {
  attr: MatchAttribute;
  claim: string;
  claimLabel: string;
  claimPlaceholder: string;
  help: string;
  onChange: (attr: MatchAttribute, claim: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <Card variant="outlined">
      <CardContent>
        <Typography variant="subtitle2">{t('adminAuth.match.title')}</Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>{t('adminAuth.match.help')}</Typography>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
          <TextField select size="small" label={t('adminAuth.match.attribute')} value={attr} sx={{ minWidth: 200 }}
            onChange={(e) => onChange(e.target.value as MatchAttribute, claim)}>
            <MenuItem value="email">{t('profile.email')}</MenuItem>
            <MenuItem value="username">{t('login.username')}</MenuItem>
          </TextField>
          <TextField size="small" fullWidth label={claimLabel} value={claim} placeholder={claimPlaceholder} helperText={help}
            onChange={(e) => onChange(attr, e.target.value)} slotProps={{ inputLabel: { shrink: true } }} />
        </Stack>
      </CardContent>
    </Card>
  );
}

const syncMethods: { key: LoginMethod; label: string }[] = [
  { key: 'ldap', label: 'authMethod.ldap' },
  { key: 'local', label: 'authMethod.password' },
  { key: 'saml', label: 'authMethod.saml' },
  { key: 'oidc', label: 'authMethod.oidc' },
];

/** LDAP > User sync: where to read users, and the last run. */
function LdapSyncCard({ ldap, status, dirty, onChange }: {
  ldap: LdapSettings;
  status: LdapSyncStatus | null;
  dirty: boolean;
  onChange: (sync: LdapSync) => void;
}) {
  const { t } = useTranslation();
  const fmt = useFormat();
  const notify = useNotify();
  const sync = ldap.sync;
  const set = <K extends keyof LdapSync>(k: K, v: LdapSync[K]) => onChange({ ...sync, [k]: v });
  const [preview, setPreview] = useState<LdapSyncPreview | null>(null);
  const [last, setLast] = useState(status);
  const [busy, setBusy] = useState<'' | 'preview' | 'run'>('');
  const list = sync.mode === 'groups' ? sync.user_groups : sync.user_ous;
  const setList = (v: string) => set(sync.mode === 'groups' ? 'user_groups' : 'user_ous', v.split('\n'));

  async function runPreview() {
    setBusy('preview');
    try {
      setPreview(await core.previewLdapSync(ldap));
    } catch (e) {
      setPreview({ ok: false, error: (e as Error).message });
    }
    setBusy('');
  }

  async function runNow() {
    setBusy('run');
    try {
      setLast(await core.runLdapSync());
      setPreview(null);
    } catch (e) {
      notify((e as Error).message, 'error');
    }
    setBusy('');
  }

  return (
    <Card variant="outlined">
      <CardContent>
        <Stack direction="row" sx={{ alignItems: 'flex-start', gap: 2 }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{t('adminAuth.sync.title')}</Typography>
            <Typography variant="body2" color="text.secondary">{t('adminAuth.sync.help')}</Typography>
          </Box>
          <Switch checked={sync.enabled} onChange={(e) => set('enabled', e.target.checked)} slotProps={{ input: { 'aria-label': t('adminAuth.sync.title') } }} />
        </Stack>
        <Stack spacing={2} sx={{ mt: 2 }}>
          <TextField select size="small" label={t('adminAuth.sync.mode')} value={sync.mode} onChange={(e) => set('mode', e.target.value as LdapSync['mode'])}>
            <MenuItem value="ous">{t('adminAuth.sync.modeOus')}</MenuItem>
            <MenuItem value="groups">{t('adminAuth.sync.modeGroups')}</MenuItem>
          </TextField>
          <TextField size="small" multiline minRows={2} label={sync.mode === 'groups' ? t('adminAuth.sync.groups') : t('adminAuth.sync.ous')}
            value={list.join('\n')} onChange={(e) => setList(e.target.value)}
            placeholder={sync.mode === 'groups' ? 'cn=Hoppa-users,ou=Groups,dc=corp,dc=local' : 'ou=Employees,ou=Users,dc=corp,dc=local'}
            helperText={sync.mode === 'groups' ? t('adminAuth.sync.groupsHelp') : t('adminAuth.sync.ousHelp')}
            slotProps={{ input: { sx: { fontFamily: 'monospace', fontSize: 13 } } }} />
          <Box>
            <Typography variant="body2">{t('adminAuth.sync.methods')}</Typography>
            <Stack direction="row" sx={{ flexWrap: 'wrap' }}>
              {syncMethods.map((m) => (
                <FormControlLabel key={m.key} label={t(m.label)} control={<Switch size="small" checked={sync.login_methods.includes(m.key)}
                  onChange={(e) => set('login_methods', e.target.checked ? [...sync.login_methods, m.key] : sync.login_methods.filter((x) => x !== m.key))} />} />
              ))}
            </Stack>
          </Box>
          <TextField type="number" size="small" label={t('adminAuth.sync.interval')} value={sync.interval_minutes} sx={{ maxWidth: 240 }}
            onChange={(e) => set('interval_minutes', Number(e.target.value) || 60)} slotProps={{ htmlInput: { min: 5, max: 1440 } }} />
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField select size="small" label={t('adminAuth.sync.missingAction')} value={sync.missing_action} sx={{ minWidth: 280 }}
              onChange={(e) => set('missing_action', e.target.value as LdapSync['missing_action'])}>
              <MenuItem value="none">{t('adminAuth.sync.missing.none')}</MenuItem>
              <MenuItem value="disable">{t('adminAuth.sync.missing.disable')}</MenuItem>
              <MenuItem value="delete">{t('adminAuth.sync.missing.delete')}</MenuItem>
            </TextField>
            {sync.missing_action !== 'none' && (
              <TextField type="number" size="small" label={t('adminAuth.sync.missingDays')} value={sync.missing_days} sx={{ maxWidth: 240 }}
                onChange={(e) => set('missing_days', Math.max(0, Math.floor(Number(e.target.value)) || 0))}
                helperText={sync.missing_days === 0 ? t('adminAuth.sync.missingNow') : t('adminAuth.sync.missingAfter', { count: sync.missing_days })}
                slotProps={{ htmlInput: { min: 0, max: 3650 } }} />
            )}
          </Stack>
          {sync.missing_action === 'delete' && <Alert severity="warning">{t('adminAuth.sync.deleteWarning')}</Alert>}
          <Typography variant="body2" color="text.secondary">{t('adminAuth.sync.rules')}</Typography>
          <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Button variant="outlined" onClick={runPreview} disabled={!!busy || !ldap.url || !list.some((v) => v.trim())}>
              {t('adminAuth.sync.preview')}
            </Button>
            <Tooltip title={dirty ? t('adminAuth.sync.saveFirst') : ''}>
              <span>
                <Button variant="outlined" onClick={runNow} disabled={!!busy || dirty || !sync.enabled || !ldap.enabled}>{t('adminAuth.sync.now')}</Button>
              </span>
            </Tooltip>
            {busy && <CircularProgress size={22} />}
          </Stack>
          {preview && (preview.ok ? (
            <Alert severity="info" icon={false}>
              <Typography variant="body2" sx={{ mb: 1 }}>
                {t('adminAuth.sync.previewSummary', { found: preview.found, create: preview.create, update: preview.update, disable: preview.disable, delete: preview.delete, enable: preview.enable, missing: preview.missing, skip: preview.skip })}
              </Typography>
              {(preview.changes ?? []).length > 0 && (
                <Table size="small">
                  <TableBody>
                    {(preview.changes ?? []).map((c, i) => (
                      <TableRow key={i}>
                        <TableCell sx={{ width: 110 }}><Chip size="small" label={t(`adminAuth.sync.action.${c.action}`)}
                          color={c.action === 'delete' ? 'error' : c.action === 'disable' ? 'warning' : c.action === 'create' ? 'success' : 'default'} /></TableCell>
                        <TableCell sx={{ fontFamily: 'monospace' }}>{c.username}</TableCell>
                        <TableCell sx={{ wordBreak: 'break-all' }}>{c.name}</TableCell>
                        <TableCell>{c.email}</TableCell>
                        <TableCell align="right">
                          {c.action === 'create' || c.action === 'update' ? t('adminAuth.sync.roles', { count: c.roles }) : ''}
                          {c.action === 'missing' && c.days !== undefined ? t(`adminAuth.sync.missingIn.${sync.missing_action}`, { count: c.days }) : ''}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </Alert>
          ) : <Alert severity="error">{preview.error}</Alert>)}
          {last && (
            <Alert severity={last.ok ? 'success' : 'error'}>
              <Typography variant="body2">
                {t('adminAuth.sync.last', { when: fmt.dateTime(last.at), found: last.found, created: last.created, updated: last.updated, disabled: last.disabled, deleted: last.deleted ?? 0, enabled: last.enabled, missing: last.missing ?? 0, skipped: last.skipped })}
              </Typography>
              {last.error && <Typography variant="body2">{last.error}</Typography>}
              {(last.problems ?? []).slice(0, 10).map((p) => <Typography key={p} variant="caption" sx={{ display: 'block' }}>{p}</Typography>)}
            </Alert>
          )}
        </Stack>
      </CardContent>
    </Card>
  );
}

function LdapSection({ ldap, syncStatus, dirty, onChange }: {
  ldap: LdapSettings;
  syncStatus: LdapSyncStatus | null;
  dirty: boolean;
  onChange: (l: LdapSettings) => void;
}) {
  const { t } = useTranslation();
  const set = <K extends keyof LdapSettings>(k: K, v: LdapSettings[K]) => onChange({ ...ldap, [k]: v });
  const field = (k: keyof LdapSettings, label: string, extra: object = {}) => (
    <TextField label={label} size="small" fullWidth value={ldap[k] as string} onChange={(e) => set(k, e.target.value as never)} {...extra} />
  );
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<LdapTestResult | null>(null);
  const [user, setUser] = useState({ username: '', password: '' });

  async function test(withUser: boolean) {
    setTesting(true);
    setResult(null);
    try {
      setResult(await core.testLdap(ldap, withUser ? user.username : '', withUser ? user.password : ''));
    } catch (e) {
      setResult({ ok: false, steps: [{ step: 'connect', ok: false, error: (e as Error).message }] });
    }
    setTesting(false);
  }

  return (
    <Stack spacing={2}>
      {field('label', t('adminAuth.ldap.label'), { helperText: t('adminAuth.ldap.labelHelp') })}
      {field('url', t('adminAuth.ldap.url'), { placeholder: 'ldaps://dc01.corp.local:636' })}
      <Stack direction="row" sx={{ flexWrap: 'wrap' }}>
        <FormControlLabel control={<Switch checked={ldap.start_tls} onChange={(e) => set('start_tls', e.target.checked)} />} label="StartTLS" />
        <FormControlLabel control={<Switch checked={ldap.insecure_skip_verify} onChange={(e) => set('insecure_skip_verify', e.target.checked)} />}
          label={t('adminAuth.ldap.skipVerify')} />
      </Stack>
      {field('ca_cert', t('adminAuth.ldap.caCert'), { multiline: true, minRows: 2, placeholder: '-----BEGIN CERTIFICATE-----', slotProps: { input: { sx: { fontFamily: 'monospace', fontSize: 12 } } } })}
      {field('bind_dn', t('adminAuth.ldap.bindDn'), { placeholder: 'cn=svc-hoppa,ou=ServiceAccounts,dc=corp,dc=local' })}
      <SecretField label={t('adminAuth.ldap.bindPassword')} isSet={ldap.bind_password_set} value={ldap.bind_password ?? ''}
        onChange={(v) => set('bind_password', v)} />
      {field('base_dn', t('adminAuth.ldap.baseDn'), { placeholder: 'dc=corp,dc=local' })}
      {field('user_filter', t('adminAuth.ldap.userFilter'), { helperText: t('adminAuth.ldap.userFilterHelp'), slotProps: { input: { sx: { fontFamily: 'monospace', fontSize: 13 } } } })}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
        {field('username_attr', t('adminAuth.ldap.usernameAttr'), { helperText: t('adminAuth.ldap.usernameAttrHelp') })}
        {field('name_attr', t('adminAuth.ldap.nameAttr'))}
        {field('email_attr', t('adminAuth.ldap.emailAttr'))}
      </Stack>
      <Typography variant="subtitle2">{t('adminAuth.ldap.groups')}</Typography>
      <Typography variant="body2" color="text.secondary">{t('adminAuth.ldap.groupsHelp')}</Typography>
      {field('group_attr', t('adminAuth.ldap.groupAttr'), { placeholder: 'memberOf' })}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
        {field('group_base_dn', t('adminAuth.ldap.groupBaseDn'), { placeholder: 'ou=Groups,dc=corp,dc=local' })}
        {field('group_name_attr', t('adminAuth.ldap.groupNameAttr'), { placeholder: 'cn' })}
      </Stack>
      {field('group_filter', t('adminAuth.ldap.groupFilter'), { helperText: t('adminAuth.ldap.groupFilterHelp'), slotProps: { input: { sx: { fontFamily: 'monospace', fontSize: 13 } } } })}

      <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
        <CardContent>
          <Typography variant="subtitle2" gutterBottom>{t('adminAuth.ldap.testTitle')}</Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} sx={{ alignItems: { sm: 'center' } }}>
            <Button variant="outlined" onClick={() => test(false)} disabled={testing || !ldap.url}>{t('adminAuth.ldap.testConnection')}</Button>
            <TextField size="small" label={t('login.username')} value={user.username} onChange={(e) => setUser({ ...user, username: e.target.value })} />
            <TextField size="small" type="password" label={t('adminAuth.ldap.testPassword')} value={user.password}
              onChange={(e) => setUser({ ...user, password: e.target.value })} autoComplete="new-password" />
            <Button variant="outlined" onClick={() => test(true)} disabled={testing || !ldap.url || !user.username}>{t('adminAuth.ldap.testLogin')}</Button>
            {testing && <CircularProgress size={22} />}
          </Stack>
          {result && (
            <Box sx={{ mt: 1.5 }}>
              <List dense disablePadding>
                {result.steps.map((s) => (
                  <ListItem key={s.step} disableGutters>
                    <ListItemIcon sx={{ minWidth: 32 }}>{s.ok ? <CheckIcon color="success" /> : <ErrorIcon color="error" />}</ListItemIcon>
                    <ListItemText primary={t(`adminAuth.ldap.step.${s.step}`)} secondary={s.error} />
                  </ListItem>
                ))}
              </List>
              {result.ok && result.users_found !== undefined && (
                <Typography variant="body2">{t('adminAuth.ldap.usersFound', { count: result.users_found })}</Typography>
              )}
              {result.user && (
                <Stack spacing={0.75} sx={{ mt: 1 }}>
                  <Typography variant="body2" sx={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{result.user.dn}</Typography>
                  <Typography variant="body2">{result.user.name || '–'} · {result.user.email || '–'}</Typography>
                  <Box>{result.user.groups.length ? result.user.groups.filter((g) => !g.includes('=')).map((g) => <Chip key={g} label={g} size="small" sx={{ mr: 0.5, mb: 0.5 }} />) : t('adminAuth.ldap.noGroups')}</Box>
                  <Alert severity={result.roles?.length ? 'success' : 'warning'}>
                    {result.roles?.length ? t('adminAuth.ldap.wouldGetRoles', { roles: result.roles.join(', ') }) : t('adminAuth.ldap.noRole')}
                  </Alert>
                  <Alert severity={result.account?.ldap_allowed && !result.account.disabled ? 'success' : 'warning'}>
                    {!result.account ? t('adminAuth.ldap.noAccount')
                      : result.account.disabled ? t('adminAuth.ldap.accountDisabled', { username: result.account.username })
                        : result.account.ldap_allowed ? t('adminAuth.ldap.accountOk', { username: result.account.username })
                          : t('adminAuth.ldap.accountNoLdap', { username: result.account.username })}
                  </Alert>
                </Stack>
              )}
            </Box>
          )}
        </CardContent>
      </Card>
      <LdapSyncCard ldap={ldap} status={syncStatus} dirty={dirty} onChange={(sync) => set('sync', sync)} />
    </Stack>
  );
}

function SamlSection({ saml, info, onChange }: { saml: SamlSettings; info: AuthSettingsPage['saml']; onChange: (s: SamlSettings) => void }) {
  const { t } = useTranslation();
  const set = <K extends keyof SamlSettings>(k: K, v: SamlSettings[K]) => onChange({ ...saml, [k]: v });
  const field = (k: keyof SamlSettings, label: string, extra: object = {}) => (
    <TextField label={label} size="small" fullWidth value={saml[k] as string} onChange={(e) => set(k, e.target.value as never)} {...extra} />
  );
  const [result, setResult] = useState<SamlTestResult | null>(null);
  const [testing, setTesting] = useState(false);
  return (
    <Stack spacing={2}>
      <Alert severity="info" icon={false} sx={{ '& .MuiAlert-message': { width: '100%' } }}>
        <Typography variant="subtitle2" gutterBottom>{t('adminAuth.saml.idpSetup')}</Typography>
        <Stack spacing={1.5} sx={{ mt: 1 }}>
          <Copyable label={t('adminAuth.saml.entityId')} value={saml.entity_id || info.entity_id} />
          <Copyable label={t('adminAuth.saml.acs')} value={info.acs_url} />
          <Copyable label={t('adminAuth.saml.metadata')} value={info.metadata_url} />
          {info.certificate && <Copyable label={t('adminAuth.saml.certificate')} value={info.certificate} />}
        </Stack>
      </Alert>
      {field('label', t('adminAuth.buttonLabel'), { placeholder: t('login.saml') })}
      {field('metadata_url', t('adminAuth.saml.metadataUrl'), { placeholder: 'https://login.microsoftonline.com/<tenant>/federationmetadata/2007-06/federationmetadata.xml?appid=<app>' })}
      {field('metadata_xml', t('adminAuth.saml.metadataXml'), { multiline: true, minRows: 3, helperText: t('adminAuth.saml.metadataXmlHelp'), slotProps: { input: { sx: { fontFamily: 'monospace', fontSize: 12 } } } })}
      {field('entity_id', t('adminAuth.saml.ownEntityId'), { placeholder: info.entity_id, helperText: t('adminAuth.saml.ownEntityIdHelp') })}
      {field('nameid_format', 'NameID format')}
      {field('attr_email', t('adminAuth.saml.attrEmail'), { helperText: t('adminAuth.saml.attrHelp') })}
      {field('attr_name', t('adminAuth.saml.attrName'))}
      {field('attr_groups', t('adminAuth.saml.attrGroups'))}
      <MatchBlock attr={saml.match_attribute} claim={saml.match_claim} claimLabel={t('adminAuth.match.samlClaim')}
        claimPlaceholder={saml.match_attribute === 'username' ? 'NameID' : t('adminAuth.match.samlDefaultEmail')}
        help={t('adminAuth.match.samlHelp')} onChange={(a, c) => onChange({ ...saml, match_attribute: a, match_claim: c })} />
      <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
        <Button variant="outlined" disabled={testing || (!saml.metadata_url && !saml.metadata_xml.trim())} onClick={async () => {
          setTesting(true);
          try {
            setResult(await core.testSaml(saml));
          } catch (e) {
            setResult({ ok: false, error: (e as Error).message });
          }
          setTesting(false);
        }}>{t('adminAuth.saml.test')}</Button>
        {testing && <CircularProgress size={22} />}
      </Stack>
      {result && (
        <Alert severity={result.ok ? 'success' : 'error'}>
          {result.ok
            ? t('adminAuth.saml.testOk', { entity: result.entity_id, sso: (result.sso_urls ?? []).join(', '), count: result.certificates ?? 0 })
            : result.error || t('adminAuth.saml.testNoSso')}
        </Alert>
      )}
    </Stack>
  );
}

const emptyProvider: OidcProviderSettings = {
  id: '', type: 'oidc', name: '', enabled: true, issuer: '', tenant_id: '', client_id: '', client_secret: '',
  client_secret_set: false, scopes: 'openid profile email', groups_claim: 'groups', match_attribute: 'email', match_claim: 'email',
};

function ProviderDialog({ provider, isNew, callback, onClose }: {
  provider: OidcProviderSettings;
  isNew: boolean;
  callback: string;
  onClose: (p: OidcProviderSettings | null) => void;
}) {
  const { t } = useTranslation();
  const [p, setP] = useState(provider);
  const set = <K extends keyof OidcProviderSettings>(k: K, v: OidcProviderSettings[K]) => setP((cur) => ({ ...cur, [k]: v }));
  const autoId = p.name.toLowerCase().normalize('NFD').replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 31);
  const id = isNew ? (p.id || autoId) : p.id;
  return (
    <Dialog open onClose={() => onClose(null)} maxWidth="sm" fullWidth>
      <DialogTitle>{isNew ? t('adminAuth.oidc.add') : t('adminAuth.oidc.edit', { name: provider.name })}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <TextField select label={t('adminAuth.oidc.type')} value={p.type} size="small" onChange={(e) => {
            const type = e.target.value as 'oidc' | 'entra';
            // Entra ID often sends no e-mail claim; the UPN (preferred_username) usually is the address.
            setP((cur) => ({ ...cur, type, match_claim: isNew && cur.match_claim === 'email' && type === 'entra' ? 'preferred_username' : cur.match_claim }));
          }}>
            <MenuItem value="oidc">{t('adminAuth.oidc.typeOidc')}</MenuItem>
            <MenuItem value="entra">Microsoft Entra ID</MenuItem>
          </TextField>
          <TextField label={t('adminAuth.oidc.name')} value={p.name} onChange={(e) => set('name', e.target.value)} size="small" required
            helperText={t('adminAuth.oidc.nameHelp')} />
          <TextField label={t('adminAuth.oidc.id')} value={id} onChange={(e) => set('id', e.target.value.toLowerCase())} size="small"
            disabled={!isNew} helperText={t('adminAuth.oidc.idHelp')} />
          <Copyable label={t('adminAuth.oidc.callback')} value={callback + (id || '…')} />
          {p.type === 'entra' ? (
            <TextField label={t('adminAuth.oidc.tenant')} value={p.tenant_id} onChange={(e) => set('tenant_id', e.target.value)} size="small"
              helperText={t('adminAuth.oidc.entraHelp')} />
          ) : (
            <TextField label="Issuer URL" value={p.issuer} onChange={(e) => set('issuer', e.target.value)} size="small"
              placeholder="https://keycloak.corp.local/realms/corp" helperText={t('adminAuth.oidc.issuerHelp')} />
          )}
          <TextField label={t('adminAuth.oidc.clientId')} value={p.client_id} onChange={(e) => set('client_id', e.target.value)} size="small" />
          <SecretField label={t('adminAuth.oidc.clientSecret')} isSet={p.client_secret_set} value={p.client_secret ?? ''}
            onChange={(v) => set('client_secret', v)} />
          <TextField label={t('adminAuth.oidc.scopes')} value={p.scopes} onChange={(e) => set('scopes', e.target.value)} size="small" />
          {p.type === 'oidc' && (
            <TextField label={t('adminAuth.oidc.groupsClaim')} value={p.groups_claim} onChange={(e) => set('groups_claim', e.target.value)} size="small"
              helperText={t('adminAuth.oidc.groupsClaimHelp')} />
          )}
          <MatchBlock attr={p.match_attribute} claim={p.match_claim} claimLabel={t('adminAuth.match.oidcClaim')}
            claimPlaceholder={p.match_attribute === 'username' ? 'preferred_username' : 'email'}
            help={t(p.type === 'entra' ? 'adminAuth.match.entraHelp' : 'adminAuth.match.oidcHelp')}
            onChange={(a, c) => setP((cur) => ({ ...cur, match_attribute: a, match_claim: c }))} />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={() => onClose(null)}>{t('common.cancel')}</Button>
        <Button variant="contained" disabled={!p.name.trim()} onClick={() => onClose({ ...p, id })}>{t('common.ok')}</Button>
      </DialogActions>
    </Dialog>
  );
}

function OidcSection({ providers, callback, onChange }: {
  providers: OidcProviderSettings[];
  callback: string;
  onChange: (p: OidcProviderSettings[]) => void;
}) {
  const { t } = useTranslation();
  const confirm = useConfirm();
  const [editing, setEditing] = useState<{ index: number; provider: OidcProviderSettings } | null>(null);
  return (
    <Card>
      <CardContent>
        <Stack direction="row" sx={{ alignItems: 'flex-start', gap: 2 }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">OpenID Connect</Typography>
            <Typography variant="body2" color="text.secondary">{t('adminAuth.oidc.help')}</Typography>
          </Box>
          <Button variant="outlined" onClick={() => setEditing({ index: -1, provider: { ...emptyProvider } })}>{t('adminAuth.oidc.add')}</Button>
        </Stack>
        {providers.length > 0 && (
          <Table size="small" sx={{ mt: 2 }}>
            <TableHead>
              <TableRow>
                <TableCell>{t('adminAuth.oidc.name')}</TableCell>
                <TableCell>{t('adminAuth.oidc.type')}</TableCell>
                <TableCell>{t('adminAuth.oidc.id')}</TableCell>
                <TableCell>{t('adminAuth.oidc.enabled')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {providers.map((p, i) => (
                <TableRow key={p.id || i}>
                  <TableCell sx={{ fontWeight: 600 }}>{p.name}</TableCell>
                  <TableCell>{p.type === 'entra' ? 'Microsoft Entra ID' : 'OIDC'}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace' }}>{p.id}</TableCell>
                  <TableCell>
                    <Switch size="small" checked={p.enabled}
                      onChange={(e) => onChange(providers.map((x, j) => (j === i ? { ...x, enabled: e.target.checked } : x)))} />
                  </TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <IconButton size="small" onClick={() => setEditing({ index: i, provider: p })} aria-label={t('common.edit')}><EditIcon fontSize="small" /></IconButton>
                    <IconButton size="small" aria-label={t('common.delete')} onClick={async () => {
                      if (await confirm({ title: t('adminAuth.oidc.deleteTitle', { name: p.name }), message: t('adminAuth.oidc.deleteMessage'), confirmText: t('common.delete'), danger: true })) {
                        onChange(providers.filter((_, j) => j !== i));
                      }
                    }}><DeleteIcon fontSize="small" /></IconButton>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
      {editing && (
        <ProviderDialog provider={editing.provider} isNew={editing.index < 0} callback={callback} onClose={(p) => {
          if (p) onChange(editing.index < 0 ? [...providers, p] : providers.map((x, j) => (j === editing.index ? p : x)));
          setEditing(null);
        }} />
      )}
    </Card>
  );
}

type Method = 'password' | 'ldap' | 'saml' | 'oidc';
const methods: { key: Method; title: string; icon: ReactNode }[] = [
  { key: 'password', title: 'adminAuth.local.title', icon: <LocalIcon /> },
  { key: 'ldap', title: 'LDAP', icon: <LdapIcon /> },
  { key: 'saml', title: 'SAML 2.0', icon: <SamlIcon /> },
  { key: 'oidc', title: 'OpenID Connect', icon: <OidcIcon /> },
];

/** One card per method: what it is and whether it is on. Picks the method shown below. */
function MethodPicker({ s, current, onPick }: { s: AuthSettings; current: Method; onPick: (m: Method) => void }) {
  const { t } = useTranslation();
  const oidcOn = s.oidc.filter((p) => p.enabled).length;
  const status: Record<Method, boolean> = { password: s.password.enabled, ldap: s.ldap.enabled, saml: s.saml.enabled, oidc: oidcOn > 0 };
  return (
    <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr 1fr', md: 'repeat(4, 1fr)' } }}>
      {methods.map((m) => {
        const selected = m.key === current;
        const on = status[m.key];
        return (
          <Card key={m.key} variant="outlined" sx={{ borderColor: selected ? 'primary.main' : 'divider', borderWidth: selected ? 2 : 1 }}>
            <CardActionArea onClick={() => onPick(m.key)} aria-pressed={selected} sx={{ height: '100%' }}>
              <CardContent sx={{ display: 'flex', flexDirection: 'column', gap: 1, p: selected ? 'calc(16px - 1px)' : 2 }}>
                <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
                  <Box sx={{ color: selected ? 'primary.main' : 'text.secondary', display: 'flex' }}>{m.icon}</Box>
                  <Chip size="small" color={on ? 'success' : 'default'} variant={on ? 'filled' : 'outlined'}
                    label={m.key === 'oidc' && on ? t('adminAuth.oidc.active', { count: oidcOn }) : on ? t('adminAuth.on') : t('adminAuth.off')} />
                </Stack>
                <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{m.title.startsWith('adminAuth.') ? t(m.title) : m.title}</Typography>
              </CardContent>
            </CardActionArea>
          </Card>
        );
      })}
    </Box>
  );
}

/** Administration > Sign-in: which methods are offered, and their settings. */
export default function AdminAuth() {
  const { t } = useTranslation();
  const notify = useNotify();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const picked = params.get('method');
  const method: Method = methods.some((m) => m.key === picked) ? (picked as Method) : 'password';
  const [page, setPage] = useState<AuthSettingsPage | null>(null);
  const [s, setS] = useState<AuthSettings | null>(null);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    core.authSettings().then((p) => { setPage(p); setS(p.settings); }, (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  if (!page || !s) return <CircularProgress />;
  const update = (next: AuthSettings) => { setS(next); setDirty(true); };

  async function save() {
    if (!s) return;
    setSaving(true);
    try {
      const saved = await core.saveAuthSettings(s);
      setS(saved);
      setDirty(false);
      notify(t('adminAuth.saved'), 'success');
    } catch (e) {
      notify((e as Error).message, 'error');
    }
    setSaving(false);
  }

  return (
    <Stack spacing={2}>
      <Stack direction="row" spacing={2} sx={{
        alignItems: 'center', position: 'sticky', top: { xs: 60, md: 0 }, zIndex: 2, bgcolor: 'background.default', py: 1,
      }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="h5">{t('adminAuth.tab')}</Typography>
          <Typography variant="body2" color="text.secondary">{t('adminAuth.intro')}</Typography>
        </Box>
        {dirty && <Chip size="small" color="warning" label={t('adminAuth.unsaved')} />}
        <Button variant="contained" disabled={!dirty || saving} onClick={save}>{t('common.save')}</Button>
      </Stack>
      <MethodPicker s={s} current={method} onPick={(m) => router.replace(`${pathname}?method=${m}`, { scroll: false })} />
      {method === 'password' && (
        <Section title={t('adminAuth.local.title')} help={t('adminAuth.local.help')} enabled={s.password.enabled}
          onToggle={(on) => update({ ...s, password: { enabled: on } })}>
          <Button variant="outlined" component={Link} href="/admin/users">{t('adminAuth.local.manage')}</Button>
        </Section>
      )}
      {method === 'ldap' && (
        <Section title="LDAP" help={t('adminAuth.ldap.help')} enabled={s.ldap.enabled} onToggle={(on) => update({ ...s, ldap: { ...s.ldap, enabled: on } })}>
          <LdapSection ldap={s.ldap} syncStatus={page.ldap_sync} dirty={dirty} onChange={(ldap) => update({ ...s, ldap })} />
        </Section>
      )}
      {method === 'saml' && (
        <Section title="SAML 2.0" help={t('adminAuth.saml.help')} enabled={s.saml.enabled} onToggle={(on) => update({ ...s, saml: { ...s.saml, enabled: on } })}>
          <SamlSection saml={s.saml} info={page.saml} onChange={(saml) => update({ ...s, saml })} />
        </Section>
      )}
      {method === 'oidc' && <OidcSection providers={s.oidc} callback={page.oidc_callback} onChange={(oidc) => update({ ...s, oidc })} />}
    </Stack>
  );
}
