'use client';
import {
  Alert, Autocomplete, Box, Button, Card, CardContent, Chip, CircularProgress, FormControlLabel, IconButton, InputAdornment, Link as MuiLink,
  ListItemText, Menu, MenuItem, Radio, Stack, Switch, Table, TableBody, TableCell, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import DeleteIcon from '@mui/icons-material/DeleteOutlined';
import Link from 'next/link';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type {
  AgentSecurity, AiModelSettings, AiProviderSettings, AiProviderTest, AiProviderType, AiTestResult, SystemSettings,
} from '@/lib/types';
import { useFormat } from '../I18nProvider';
import { useConfirm } from '../Dialogs';
import { useNotify } from '../Notify';

/** Loads and saves the system settings document shared by General and AI assistant. */
function useSystemSettings() {
  const { t } = useTranslation();
  const notify = useNotify();
  const [s, setS] = useState<SystemSettings | null>(null);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    core.systemSettings().then((v) => setS(v), (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  const update = useCallback((next: SystemSettings) => { setS(next); setDirty(true); }, []);

  async function save() {
    if (!s) return;
    setSaving(true);
    try {
      const saved = await core.saveSystemSettings(s);
      setS(saved);
      setDirty(false);
      notify(t('system.saved'), 'success');
    } catch (e) {
      notify((e as Error).message, 'error');
    }
    setSaving(false);
  }

  return { s, update, dirty, saving, save };
}

function Header({ title, intro, dirty, saving, onSave }: { title: string; intro: string; dirty: boolean; saving: boolean; onSave: () => void }) {
  const { t } = useTranslation();
  return (
    <Stack direction="row" spacing={2} sx={{
      alignItems: 'center', position: 'sticky', top: { xs: 60, md: 0 }, zIndex: 2, bgcolor: 'background.default', py: 1,
    }}>
      <Box sx={{ flex: 1 }}>
        <Typography variant="h5">{title}</Typography>
        <Typography variant="body2" color="text.secondary">{intro}</Typography>
      </Box>
      {dirty && <Chip size="small" color="warning" label={t('adminAuth.unsaved')} />}
      <Button variant="contained" disabled={!dirty || saving} onClick={onSave}>{t('common.save')}</Button>
    </Stack>
  );
}

function SettingCard({ title, help, control, children }: { title: string; help?: ReactNode; control?: ReactNode; children?: ReactNode }) {
  return (
    <Card>
      <CardContent>
        <Stack direction="row" sx={{ alignItems: 'flex-start', gap: 2 }}>
          <Box sx={{ flex: 1 }}>
            <Typography variant="h6">{title}</Typography>
            {help && <Typography variant="body2" color="text.secondary">{help}</Typography>}
          </Box>
          {control}
        </Stack>
        {children && <Box sx={{ mt: 2 }}>{children}</Box>}
      </CardContent>
    </Card>
  );
}

const num = (v: string) => (v === '' ? 0 : Math.max(0, Math.floor(Number(v)) || 0));

/** Administration > General: PIN lookup and device clean-up. */
export function AdminGeneral() {
  const { t } = useTranslation();
  const { s, update, dirty, saving, save } = useSystemSettings();
  if (!s) return <CircularProgress />;
  return (
    <Stack spacing={2}>
      <Header title={t('system.general')} intro={t('system.generalIntro')} dirty={dirty} saving={saving} onSave={save} />
      <SettingCard title={t('system.pinReveal')} help={t('system.pinRevealHelp')}
        control={<Switch checked={s.pin_reveal} onChange={(e) => update({ ...s, pin_reveal: e.target.checked })}
          slotProps={{ input: { 'aria-label': t('system.pinReveal') } }} />}>
        {s.pin_reveal && <Alert severity="warning">{t('system.pinRevealWarning')}</Alert>}
        <Typography variant="body2" color="text.secondary" sx={{ mt: s.pin_reveal ? 1.5 : 0 }}>
          {t('system.pinRevealRoles')} <MuiLink component={Link} href="/admin/roles">{t('admin.roles')}</MuiLink>
        </Typography>
      </SettingCard>
      <SettingCard title={t('system.deviceRetention')} help={t('system.deviceRetentionHelp')}>
        <TextField type="number" size="small" label={t('system.days')} value={s.device_retention_days}
          onChange={(e) => update({ ...s, device_retention_days: num(e.target.value) })} sx={{ width: 200 }}
          helperText={s.device_retention_days === 0 ? t('system.keepForever') : undefined}
          slotProps={{ htmlInput: { min: 0, max: 3650 } }} />
      </SettingCard>
      <SettingCard title={t('system.noticeFrom')} help={t('system.noticeFromHelp')}>
        <TextField size="small" label={t('system.sender')} value={s.notice_from} sx={{ width: 320, maxWidth: '100%' }}
          onChange={(e) => update({ ...s, notice_from: e.target.value })} slotProps={{ htmlInput: { maxLength: 60 } }} />
      </SettingCard>
    </Stack>
  );
}

type ProviderKind = { type: AiProviderType; name: string; keyRequired: boolean; models: boolean; defaultUrl: string };

const kinds: ProviderKind[] = [
  { type: 'anthropic', name: 'Claude (Anthropic)', keyRequired: true, models: true, defaultUrl: 'https://api.anthropic.com/v1' },
  { type: 'openai', name: 'OpenAI', keyRequired: true, models: true, defaultUrl: 'https://api.openai.com/v1' },
  { type: 'azure', name: 'Azure OpenAI', keyRequired: true, models: false, defaultUrl: '' },
  { type: 'ollama', name: 'Ollama', keyRequired: false, models: true, defaultUrl: 'http://host.docker.internal:11434/v1' },
  { type: 'compatible', name: 'OpenAI-compatible', keyRequired: false, models: true, defaultUrl: '' },
];
const kindOf = (type: AiProviderType) => kinds.find((k) => k.type === type) ?? kinds[0];

const MASK = '••••••••••••••••••••••••••••••••';

/** API key field: shows a mask while a key is stored, empty when there is none. */
function KeyField({ p, required, onChange }: { p: AiProviderSettings; required: boolean; onChange: (next: AiProviderSettings) => void }) {
  const { t } = useTranslation();
  const stored = p.api_key_set && !p.clear_key;
  const typing = !!p.api_key;
  let help = stored ? t('system.keyStored') : required ? t('system.keyNone') : t('system.keyNoneOptional');
  if (p.clear_key) help = t('system.keyRemoving');
  if (typing && p.api_key_set) help = t('system.keyReplacing');
  return (
    <Box>
      <TextField type="password" size="small" fullWidth autoComplete="new-password"
        label={required ? t('system.apiKey') : t('system.apiKeyOptional')}
        value={p.api_key ?? ''} placeholder={stored ? MASK : ''}
        onChange={(e) => onChange({ ...p, api_key: e.target.value, clear_key: false })}
        sx={stored && !typing ? { '& input::placeholder': { opacity: 1, color: 'text.primary', letterSpacing: 1 } } : undefined}
        slotProps={{
          inputLabel: stored ? { shrink: true } : undefined,
          input: {
            endAdornment: stored ? (
              <InputAdornment position="end">
                <Chip size="small" color="success" variant="outlined" label={t('system.keySaved')} />
              </InputAdornment>
            ) : undefined,
          },
        }}
        helperText={help} />
      {stored && !typing && (
        <Button size="small" color="error" onClick={() => onChange({ ...p, api_key: '', clear_key: true })}>{t('system.removeKey')}</Button>
      )}
      {p.clear_key && <Button size="small" onClick={() => onChange({ ...p, clear_key: false })}>{t('system.undo')}</Button>}
    </Box>
  );
}

/** One provider's settings: only the fields its type uses. */
function ProviderCard({ p, modelCount, onChange, onDelete }: {
  p: AiProviderSettings;
  modelCount: number;
  onChange: (next: AiProviderSettings) => void;
  onDelete: () => void;
}) {
  const { t } = useTranslation();
  const kind = kindOf(p.type);
  const [advanced, setAdvanced] = useState(false);
  const set = (k: keyof AiProviderSettings) => (e: { target: { value: string } }) => onChange({ ...p, [k]: e.target.value });
  const baseUrl = (label: string, help: string, required = false, example = kind.defaultUrl || 'https://llm.corp.local/v1') => (
    <TextField size="small" fullWidth label={label} value={p.base_url} onChange={set('base_url')} required={required}
      placeholder={example} helperText={help} slotProps={{ inputLabel: { shrink: true } }} />
  );
  return (
    <Card variant="outlined">
      <CardContent>
        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', mb: 2 }}>
          <Chip label={kind.name} color="primary" variant="outlined" />
          <TextField size="small" label={t('system.providerName')} value={p.name} onChange={set('name')} sx={{ flex: 1 }} />
          <Tooltip title={modelCount ? t('system.deleteProviderModels', { count: modelCount }) : t('common.delete')}>
            <IconButton aria-label={t('common.delete')} onClick={onDelete}><DeleteIcon /></IconButton>
          </Tooltip>
        </Stack>
        <Stack spacing={2}>
          {p.type === 'azure' && (
            <TextField size="small" fullWidth label={t('system.azureResource')} value={p.resource} onChange={set('resource')}
              placeholder="my-openai" required={!p.base_url}
              helperText={t('system.azureResourceHelp', { url: `https://${p.resource || '<resource>'}.openai.azure.com` })} />
          )}
          {p.type === 'ollama' && baseUrl(t('system.serverUrl'), t('system.ollamaUrlHelp'))}
          {p.type === 'compatible' && baseUrl(t('system.serverUrl'), t('system.compatibleUrlHelp'), true)}
          {p.type !== 'ollama' && <KeyField p={p} required={kind.keyRequired} onChange={onChange} />}
          <Box>
            <Button size="small" onClick={() => setAdvanced(!advanced)}>
              {advanced ? t('system.hideAdvanced') : t('system.showAdvanced')}
            </Button>
          </Box>
          {advanced && (
            <Stack spacing={2}>
              {(p.type === 'anthropic' || p.type === 'openai') && baseUrl(t('system.baseUrl'), t('system.baseUrlProxyHelp', { url: kind.defaultUrl }))}
              {p.type === 'azure' && (
                <>
                  {baseUrl(t('system.azureEndpoint'), t('system.azureEndpointHelp'), false, 'https://my-openai.openai.azure.com/openai')}
                  <TextField size="small" fullWidth label={t('system.apiVersion')} value={p.api_version} onChange={set('api_version')}
                    placeholder="v1" helperText={t('system.apiVersionHelp')} />
                </>
              )}
              {p.type === 'ollama' && <KeyField p={p} required={false} onChange={onChange} />}
              <Typography variant="caption" color="text.secondary">{t('system.providerId', { id: p.id })}</Typography>
            </Stack>
          )}
        </Stack>
      </CardContent>
    </Card>
  );
}

/** Administration > AI assistant. */
export function AdminAi() {
  const { t } = useTranslation();
  const confirm = useConfirm();
  const { s, update, dirty, saving, save } = useSystemSettings();
  const [tests, setTests] = useState<Record<string, AiTestResult | 'running'>>({});
  const [addMenu, setAddMenu] = useState<HTMLElement | null>(null);
  if (!s) return <CircularProgress />;
  const ai = s.ai;
  const setAi = (next: Partial<SystemSettings['ai']>) => update({ ...s, ai: { ...ai, ...next } });
  const idOf = (m: AiModelSettings) => `${m.provider}:${m.model}`;
  const providerById = (id: string) => ai.providers.find((p) => p.id === id);
  const forRequest = (p: AiProviderSettings) => ({
    id: p.id, type: p.type, api_key: p.api_key || undefined, base_url: p.base_url, resource: p.resource, api_version: p.api_version,
  });

  function addProvider(kind: ProviderKind) {
    setAddMenu(null);
    let id: string = kind.type;
    for (let i = 2; ai.providers.some((p) => p.id === id); i++) id = `${kind.type}-${i}`;
    const p: AiProviderSettings = {
      id, type: kind.type, name: kind.name, api_key: '', api_key_set: false, base_url: kind.type === 'ollama' ? kind.defaultUrl : '',
      resource: '', api_version: '',
    };
    setAi({ providers: [...ai.providers, p] });
  }

  async function deleteProvider(p: AiProviderSettings) {
    const count = ai.models.filter((m) => m.provider === p.id).length;
    if (count && !(await confirm({
      title: t('system.deleteProviderTitle', { name: p.name }), message: t('system.deleteProviderModels', { count }),
      confirmText: t('common.delete'), danger: true,
    }))) return;
    const models = ai.models.filter((m) => m.provider !== p.id);
    setAi({
      providers: ai.providers.filter((x) => x.id !== p.id), models,
      default_model: models.some((m) => idOf(m) === ai.default_model) ? ai.default_model : models[0] ? idOf(models[0]) : '',
    });
  }

  async function test(m: AiModelSettings) {
    const id = idOf(m);
    const p = providerById(m.provider);
    if (!p) return;
    setTests((x) => ({ ...x, [id]: 'running' }));
    let r: AiTestResult;
    try {
      r = await core.testAiModel({ provider: forRequest(p), model: m.model });
    } catch (e) {
      r = { ok: false, error: (e as Error).message };
    }
    setTests((x) => ({ ...x, [id]: r }));
  }

  return (
    <Stack spacing={2}>
      <Header title={t('system.ai')} intro={t('system.aiIntro')} dirty={dirty} saving={saving} onSave={save} />
      <SettingCard title={t('system.aiEnabled')} help={t('system.aiEnabledHelp')}
        control={<Switch checked={ai.enabled} onChange={(e) => setAi({ enabled: e.target.checked, screenshots: e.target.checked && ai.screenshots })}
          slotProps={{ input: { 'aria-label': t('system.aiEnabled') } }} />}>
        <Stack spacing={2}>
          <Box>
            <FormControlLabel disabled={!ai.enabled}
              control={<Switch checked={ai.screenshots} onChange={(e) => setAi({ screenshots: e.target.checked })} />}
              label={t('system.aiScreenshots')} />
            <Typography variant="body2" color="text.secondary">{t('system.aiScreenshotsHelp')}</Typography>
          </Box>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField type="number" size="small" label={t('system.aiRetention')} sx={{ flex: 1 }} value={ai.retention_days}
              onChange={(e) => setAi({ retention_days: num(e.target.value) })} slotProps={{ htmlInput: { min: 1, max: 3650 } }} />
            <TextField type="number" size="small" label={t('system.aiRequests')} sx={{ flex: 1 }} value={ai.requests_per_hour}
              onChange={(e) => setAi({ requests_per_hour: num(e.target.value) })} slotProps={{ htmlInput: { min: 1, max: 10000 } }} />
            <TextField type="number" size="small" label={t('system.aiTokens')} sx={{ flex: 1 }} value={ai.max_output_tokens}
              onChange={(e) => setAi({ max_output_tokens: num(e.target.value) })} slotProps={{ htmlInput: { min: 100, max: 64000, step: 100 } }} />
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {t('system.aiRoles')} <MuiLink component={Link} href="/admin/roles">{t('admin.roles')}</MuiLink>
          </Typography>
        </Stack>
      </SettingCard>

      <SettingCard title={t('system.providers')} help={t('system.providersHelp')}
        control={<Button variant="outlined" onClick={(e) => setAddMenu(e.currentTarget)}>{t('system.addProvider')}</Button>}>
        <Menu anchorEl={addMenu} open={!!addMenu} onClose={() => setAddMenu(null)}>
          {kinds.map((k) => (
            <MenuItem key={k.type} onClick={() => addProvider(k)}>
              <ListItemText primary={k.name} secondary={t(`system.kind.${k.type}`)} />
            </MenuItem>
          ))}
        </Menu>
        {ai.providers.length === 0 && <Alert severity="info">{t('system.noProviders')}</Alert>}
        <Stack spacing={2}>
          {ai.providers.map((p, i) => (
            <ProviderCard key={p.id} p={p} modelCount={ai.models.filter((m) => m.provider === p.id).length}
              onChange={(next) => setAi({ providers: ai.providers.map((x, j) => (j === i ? next : x)) })}
              onDelete={() => deleteProvider(p)} />
          ))}
        </Stack>
      </SettingCard>

      <SettingCard title={t('system.models')} help={t('system.modelsHelp')}>
        {ai.models.length > 0 && (
          <Table size="small" sx={{ mb: 2 }}>
            <TableHead>
              <TableRow>
                <TableCell padding="checkbox">{t('system.default')}</TableCell>
                <TableCell>{t('system.modelLabel')}</TableCell>
                <TableCell>{t('system.provider')}</TableCell>
                <TableCell>{t('system.model')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {ai.models.map((m, i) => {
                const id = idOf(m);
                const r = tests[id];
                return (
                  <TableRow key={id}>
                    <TableCell padding="checkbox">
                      <Radio size="small" checked={ai.default_model === id || (!ai.models.some((x) => idOf(x) === ai.default_model) && i === 0)}
                        onChange={() => setAi({ default_model: id })} slotProps={{ input: { 'aria-label': t('system.default') } }} />
                    </TableCell>
                    <TableCell>
                      <TextField variant="standard" size="small" value={m.label} fullWidth
                        onChange={(e) => setAi({ models: ai.models.map((x, j) => (j === i ? { ...x, label: e.target.value } : x)) })} />
                    </TableCell>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{providerById(m.provider)?.name ?? m.provider}</TableCell>
                    <TableCell sx={{ fontFamily: 'monospace' }}>{m.model}</TableCell>
                    <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                      {r && r !== 'running' && (
                        <Tooltip title={r.ok ? `${r.reply ?? ''} (${r.ms} ms)` : r.error ?? ''}>
                          <Chip size="small" sx={{ mr: 1, maxWidth: 260 }} color={r.ok ? 'success' : 'error'}
                            label={r.ok ? t('system.testOk', { ms: r.ms }) : r.error} />
                        </Tooltip>
                      )}
                      <Button size="small" onClick={() => test(m)} disabled={r === 'running'}>
                        {r === 'running' ? <CircularProgress size={16} /> : t('system.test')}
                      </Button>
                      <IconButton size="small" aria-label={t('common.delete')}
                        onClick={() => setAi({ models: ai.models.filter((_, j) => j !== i) })}><DeleteIcon fontSize="small" /></IconButton>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
        {ai.providers.length === 0
          ? <Alert severity="info">{t('system.addProviderFirst')}</Alert>
          : <AddModel providers={ai.providers} existing={ai.models.map(idOf)} forRequest={forRequest}
            onAdd={(m) => setAi({ models: [...ai.models, m], default_model: ai.default_model || idOf(m) })} />}
      </SettingCard>
    </Stack>
  );
}

function AddModel({ providers, existing, forRequest, onAdd }: {
  providers: AiProviderSettings[];
  existing: string[];
  forRequest: (p: AiProviderSettings) => AiProviderTest['provider'];
  onAdd: (m: AiModelSettings) => void;
}) {
  const { t } = useTranslation();
  const [providerId, setProviderId] = useState(providers[0].id);
  const [model, setModel] = useState('');
  const [label, setLabel] = useState('');
  const [options, setOptions] = useState<{ model: string; label: string }[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const provider = providers.find((p) => p.id === providerId) ?? providers[0];
  const canList = kindOf(provider.type).models;

  async function load() {
    setLoading(true);
    setError('');
    try {
      const r = await core.listAiModels({ provider: forRequest(provider) });
      if (r.ok) setOptions(r.models ?? []);
      else setError(r.error ?? '');
    } catch (e) {
      setError((e as Error).message);
    }
    setLoading(false);
  }

  const id = `${provider.id}:${model.trim()}`;
  return (
    <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
      <CardContent>
        <Typography variant="subtitle2" gutterBottom>{t('system.addModel')}</Typography>
        <Stack direction={{ xs: 'column', md: 'row' }} spacing={1.5} sx={{ alignItems: { md: 'center' } }}>
          <TextField select size="small" label={t('system.provider')} value={provider.id} sx={{ minWidth: 200 }}
            onChange={(e) => { setProviderId(e.target.value); setOptions([]); setError(''); }}>
            {providers.map((p) => <MenuItem key={p.id} value={p.id}>{p.name}</MenuItem>)}
          </TextField>
          <Autocomplete freeSolo size="small" sx={{ flex: 1, minWidth: 240 }} options={options.map((o) => o.model)} inputValue={model}
            onInputChange={(_, v) => {
              setModel(v);
              const o = options.find((x) => x.model === v);
              if (o && !label) setLabel(o.label);
            }}
            renderInput={(params) => (
              <TextField {...params} label={provider.type === 'azure' ? t('system.deployment') : t('system.model')}
                placeholder={provider.type === 'azure' ? 'gpt-4o' : provider.type === 'anthropic' ? 'claude-sonnet-5-5' : ''} />
            )} />
          {canList && <Button onClick={load} disabled={loading}>{loading ? <CircularProgress size={16} /> : t('system.loadModels')}</Button>}
          <TextField size="small" label={t('system.modelLabel')} value={label} onChange={(e) => setLabel(e.target.value)} />
          <Button variant="outlined" disabled={!model.trim() || existing.includes(id)} onClick={() => {
            onAdd({ provider: provider.id, model: model.trim(), label: label.trim() || model.trim() });
            setModel('');
            setLabel('');
          }}>{t('common.add')}</Button>
        </Stack>
        {provider.type === 'azure' && <Typography variant="caption" color="text.secondary">{t('system.deploymentHelp')}</Typography>}
        {error && <Alert severity="error" sx={{ mt: 1.5 }}>{error}</Alert>}
        {!error && options.length > 0 && (
          <Typography variant="caption" color="text.secondary">{t('system.modelsLoaded', { count: options.length })}</Typography>
        )}
      </CardContent>
    </Card>
  );
}

/** Administration > Clients: agent certificates and how agents may register. */
export function AdminAgentSecurity() {
  const { t } = useTranslation();
  const fmt = useFormat();
  const { s, update, dirty, saving, save } = useSystemSettings();
  const [info, setInfo] = useState<AgentSecurity | null>(null);
  const reload = useCallback(() => { core.agentSecurity().then(setInfo, () => {}); }, []);
  useEffect(reload, [reload]);
  if (!s) return <CircularProgress />;
  const certs = s.agent_certs;
  const without = info ? info.devices - info.with_cert : 0;
  return (
    <Stack spacing={2}>
      <Header title={t('agents.title')} intro={t('agents.intro')} dirty={dirty} saving={saving} onSave={async () => { await save(); reload(); }} />
      <SettingCard title={t('agents.certs')} help={t('agents.certsHelp')}>
        <Stack spacing={2}>
          <TextField select size="small" label={t('agents.mode')} value={certs.mode} sx={{ maxWidth: 420 }}
            onChange={(e) => update({ ...s, agent_certs: { ...certs, mode: e.target.value as typeof certs.mode } })}
            helperText={t(`agents.modeHelp.${certs.mode}`)}>
            <MenuItem value="off">{t('agents.modes.off')}</MenuItem>
            <MenuItem value="on">{t('agents.modes.on')}</MenuItem>
            <MenuItem value="required">{t('agents.modes.required')}</MenuItem>
          </TextField>
          {certs.mode === 'required' && without > 0 && (
            <Alert severity="warning">{t('agents.requiredWarning', { count: without })}</Alert>
          )}
          <TextField select size="small" label={t('agents.lifetime')} value={certs.lifetime_days} sx={{ maxWidth: 420 }}
            disabled={certs.mode === 'off'} helperText={t('agents.lifetimeHelp')}
            onChange={(e) => update({ ...s, agent_certs: { ...certs, lifetime_days: Number(e.target.value) as typeof certs.lifetime_days } })}>
            <MenuItem value={30}>{t('agents.days', { count: 30 })}</MenuItem>
            <MenuItem value={90}>{t('agents.days', { count: 90 })}</MenuItem>
            <MenuItem value={365}>{t('agents.days', { count: 365 })}</MenuItem>
          </TextField>
          {info && (
            <Typography variant="body2">
              {t('agents.counts', { total: info.devices, valid: info.with_cert, expiring: info.expiring, none: without })}
            </Typography>
          )}
          {info?.ca ? (
            <Alert severity="info" icon={false}>
              <Typography variant="body2">{t('agents.ca', { subject: info.ca.subject, date: fmt.date(info.ca.not_after) })}</Typography>
              <Typography variant="caption" sx={{ fontFamily: 'monospace', wordBreak: 'break-all', display: 'block', my: 0.5 }}>
                SHA-256 {info.ca.fingerprint.match(/../g)?.join(':')}
              </Typography>
              <Button size="small" href="/api/core/admin/agent-ca.pem">{t('agents.downloadCA')}</Button>
            </Alert>
          ) : <Typography variant="body2" color="text.secondary">{t('agents.noCA')}</Typography>}
        </Stack>
      </SettingCard>
      <SettingCard title={t('agents.enrollKey')} help={t('agents.enrollKeyHelp')}
        control={<Switch checked={s.enroll_key_allowed} onChange={(e) => update({ ...s, enroll_key_allowed: e.target.checked })}
          slotProps={{ input: { 'aria-label': t('agents.enrollKey') } }} />}>
        <SharedEnrollKey value={s.enroll_key ?? ''} source={info?.enroll_key_source ?? 'none'} disabled={!s.enroll_key_allowed}
          onChange={(v) => update({ ...s, enroll_key: v })} />
      </SettingCard>
    </Stack>
  );
}

/** The shared enrollment key: masked when saved, shown on request, replaceable. */
function SharedEnrollKey({ value, source, disabled, onChange }: {
  value: string;
  source: AgentSecurity['enroll_key_source'];
  disabled: boolean;
  onChange: (v: string) => void;
}) {
  const { t } = useTranslation();
  const notify = useNotify();
  const [shown, setShown] = useState('');
  const stored = source !== 'none' && !value;

  async function reveal() {
    try {
      setShown((await core.revealEnrollKey()).key);
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  function generate() {
    const bytes = crypto.getRandomValues(new Uint8Array(24));
    onChange(btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''));
    setShown('');
  }

  return (
    <Stack spacing={1}>
      <TextField size="small" fullWidth label={t('agents.enrollKeyValue')} disabled={disabled}
        type={value || shown ? 'text' : 'password'} value={value || shown} autoComplete="off"
        onChange={(e) => { setShown(''); onChange(e.target.value); }}
        placeholder={stored ? '••••••••••••••••••••' : ''}
        helperText={value ? t('agents.enrollKeyNew') : t(`agents.enrollKeySource.${source}`)}
        sx={stored && !shown ? { '& input::placeholder': { opacity: 1, color: 'text.primary', letterSpacing: 1 } } : undefined}
        slotProps={{
          inputLabel: stored || value || shown ? { shrink: true } : undefined,
          input: { sx: { fontFamily: 'monospace' } },
        }} />
      <Stack direction="row" spacing={1}>
        {stored && !shown && <Button size="small" onClick={reveal} disabled={disabled}>{t('agents.enrollKeyShow')}</Button>}
        <Button size="small" onClick={generate} disabled={disabled}>{t('agents.enrollKeyGenerate')}</Button>
      </Stack>
      {value && source !== 'none' && <Alert severity="info">{t('agents.enrollKeyChange')}</Alert>}
    </Stack>
  );
}
