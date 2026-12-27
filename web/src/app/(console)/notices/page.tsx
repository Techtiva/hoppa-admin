'use client';
import {
  Alert, Box, Button, Card, CardContent, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel,
  MenuItem, Radio, RadioGroup, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField,
  Typography,
} from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useBrand } from '@/components/BrandProvider';
import GroupPicker from '@/components/admin/GroupPicker';
import { useMe } from '@/components/AppShell';
import { useConfirm } from '@/components/Dialogs';
import { useFormat } from '@/components/I18nProvider';
import { useNotify } from '@/components/Notify';
import { core } from '@/lib/api';
import type { Device, Group, Notice } from '@/lib/types';

const MAX = 500;
const validity = [1, 4, 8, 24, 72];

function status(n: Notice, now: number): { state: 'revoked' | 'expired' | 'active'; color: 'primary' | 'default' | 'error' } {
  if (n.revoked_at) return { state: 'revoked', color: 'error' };
  if (new Date(n.expires_at).getTime() <= now) return { state: 'expired', color: 'default' };
  return { state: 'active', color: 'primary' };
}

/** How the popup looks on the clients (see libs/notify). */
function Preview({ body, from, now }: { body: string; from: string; now: number }) {
  const { colors } = useBrand();
  const { t } = useTranslation();
  const fmt = useFormat();
  const time = now ? fmt.time(now) : '';
  return (
    // The client popup is always light, so the preview keeps fixed colours in dark mode too.
    <Box sx={{ width: 360, maxWidth: '100%', bgcolor: '#fff', color: '#1f2a33', border: `1px solid ${colors.divider}`, borderTop: `4px solid ${colors.primary}`,
      boxShadow: '0 4px 14px rgba(0,0,0,.18)', p: 2, pt: 1.5 }}>
      <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', mb: 1 }}>
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src="/brand/logo.svg" alt="" width={22} height={22} />
        <Typography sx={{ fontWeight: 600, flex: 1, fontSize: 14 }}>{t('nav.notices')}</Typography>
        <CloseIcon fontSize="small" sx={{ color: '#5b6a75' }} />
      </Stack>
      <Typography sx={{ fontSize: 14, whiteSpace: 'pre-wrap', wordBreak: 'break-word', minHeight: 20 }}>
        {body || <Box component="span" sx={{ color: '#9aa5ae' }}>{t('notices.previewPlaceholder')}</Box>}
      </Typography>
      <Typography sx={{ fontSize: 11.5, color: '#5b6a75', mt: 1.5 }}>{time ? `${from} · ${time}` : from}</Typography>
    </Box>
  );
}

export default function NoticesPage() {
  const me = useMe();
  const notify = useNotify();
  const confirm = useConfirm();
  const { t } = useTranslation();
  const fmt = useFormat();
  const hoursLabel = (h: number) => t('notices.hours', { count: h });
  const [notices, setNotices] = useState<Notice[] | null>(null);
  const [groups, setGroups] = useState<Group[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [body, setBody] = useState('');
  const [target, setTarget] = useState<'all' | 'groups'>('all');
  const [picked, setPicked] = useState<number[]>([]);
  const [hours, setHours] = useState(8);
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(0);
  const [sender, setSender] = useState('');

  const load = useCallback(() => {
    Promise.all([core.notices(), core.groups(), core.devices()]).then(
      ([n, g, d]) => { setNotices(n); setGroups(g); setDevices(d); setNow(Date.now()); },
      (e: Error) => notify(e.message, 'error'),
    );
  }, [notify]);

  useEffect(() => {
    if (!me?.permissions.admin) return;
    load();
    core.systemSettings().then((s) => setSender(s.notice_from), () => {});
    const timer = setInterval(() => { if (!document.hidden) load(); }, 15000);
    return () => clearInterval(timer);
  }, [me, load]);

  const reach = useMemo(() => {
    const inScope = devices.filter((d) => target === 'all' || (d.group_id != null && picked.includes(d.group_id)));
    return { total: inScope.length, online: inScope.filter((d) => d.online).length };
  }, [devices, target, picked]);

  if (me && !me.permissions.admin) return <Alert severity="warning">{t('notices.adminOnly')}</Alert>;

  const from = sender || notices?.[0]?.from || 'IT';
  const length = [...body.trim()].length;
  const canSend = length > 0 && length <= MAX && (target === 'all' || picked.length > 0);
  const targetLabel = target === 'all'
    ? t('notices.allClientsLower')
    : groups.filter((g) => picked.includes(g.id)).map((g) => g.name).join(', ');

  async function send() {
    setBusy(true);
    try {
      const r = await core.sendNotice({ body: body.trim(), all_clients: target === 'all', groups: target === 'all' ? [] : picked, hours });
      notify(t('notices.sent', { count: r.sent }), 'success');
      setBody('');
      setConfirming(false);
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    } finally {
      setBusy(false);
    }
  }

  async function revoke(n: Notice) {
    const ok = await confirm({
      title: t('notices.revokeTitle'),
      message: t('notices.revokeMessage'),
      confirmText: t('notices.revoke'),
      danger: true,
    });
    if (!ok) return;
    try {
      await core.revokeNotice(n.id);
      notify(t('notices.revoked'), 'success');
      load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  }

  return (
    <Stack spacing={2}>
      <Card>
        <CardContent>
          <Typography variant="h6">{t('notices.sendTitle')}</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
            {t('notices.sendHelp')}
          </Typography>
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={3}>
            <Stack spacing={2} sx={{ flex: 1, minWidth: 0 }}>
              <TextField label={t('notices.message')} multiline minRows={4} value={body} onChange={(e) => setBody(e.target.value)}
                error={length > MAX} helperText={t('notices.lengthHelp', { length, max: MAX })} />
              <RadioGroup row value={target} onChange={(e) => setTarget(e.target.value as 'all' | 'groups')}>
                <FormControlLabel value="all" control={<Radio />} label={t('notices.allClients')} />
                <FormControlLabel value="groups" control={<Radio />} label={t('notices.selectedGroups')} />
              </RadioGroup>
              {target === 'groups' && (
                <GroupPicker groups={groups} value={picked} onChange={setPicked} label={t('groups.title')} />
              )}
              <TextField select label={t('notices.validity')} value={hours} onChange={(e) => setHours(Number(e.target.value))}
                sx={{ maxWidth: 320 }} helperText={t('notices.validityHelp')}>
                {validity.map((h) => <MenuItem key={h} value={h}>{hoursLabel(h)}</MenuItem>)}
              </TextField>
              <Box>
                <Button variant="contained" disabled={!canSend} onClick={() => setConfirming(true)}>{t('notices.sendButton')}</Button>
              </Box>
            </Stack>
            <Box>
              <Typography variant="subtitle2" color="text.secondary" gutterBottom>{t('notices.preview')}</Typography>
              <Preview body={body.trim()} from={from} now={now} />
            </Box>
          </Stack>
        </CardContent>
      </Card>

      <Card>
        <Box sx={{ p: 2 }}><Typography variant="h6">{t('notices.sentTitle')}</Typography></Box>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>{t('notices.sentAt')}</TableCell>
                <TableCell>{t('notices.message')}</TableCell>
                <TableCell>{t('notices.recipients')}</TableCell>
                <TableCell>{t('sessions.statusLabel')}</TableCell>
                <TableCell align="right">{t('notices.delivered')}</TableCell>
                <TableCell>{t('notices.sentBy')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {(notices ?? []).map((n) => {
                const st = status(n, now);
                return (
                  <TableRow key={n.id} hover>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTime(n.created_at)}</TableCell>
                    <TableCell sx={{ maxWidth: 420 }}>
                      <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
                        {n.body}
                      </Typography>
                    </TableCell>
                    <TableCell>{n.all_clients ? t('notices.allClients') : groups.filter((g) => n.groups.includes(g.id)).map((g) => g.name).join(', ') || '–'}</TableCell>
                    <TableCell>
                      <Chip size="small" variant="outlined" color={st.color} label={t(`notices.state.${st.state}`)} />
                      {st.state === 'active' && (
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                          {t('notices.until', { time: fmt.dateTime(n.expires_at) })}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell align="right">{n.delivered}</TableCell>
                    <TableCell>{n.created_by_name}</TableCell>
                    <TableCell align="right">
                      {st.state === 'active' && <Button size="small" color="error" onClick={() => revoke(n)}>{t('notices.revoke')}</Button>}
                    </TableCell>
                  </TableRow>
                );
              })}
              {notices && notices.length === 0 && (
                <TableRow><TableCell colSpan={7} align="center" sx={{ py: 5, color: 'text.secondary' }}>{t('notices.empty')}</TableCell></TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </Card>

      <Dialog open={confirming} onClose={() => setConfirming(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('notices.confirmTitle', { target: targetLabel })}</DialogTitle>
        <DialogContent>
          <Typography gutterBottom>
            {t('notices.confirmReach', { online: reach.online, total: reach.total, within: hoursLabel(hours) })}
          </Typography>
          <Box sx={{ mt: 2 }}><Preview body={body.trim()} from={from} now={now} /></Box>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setConfirming(false)}>{t('common.cancel')}</Button>
          <Button variant="contained" disabled={busy} onClick={send}>{t('notices.send')}</Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
