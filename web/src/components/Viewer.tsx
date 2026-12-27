'use client';
import {
  AppBar, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Divider, IconButton,
  MenuItem, Select, TextField, ToggleButton, ToggleButtonGroup, Toolbar, Tooltip, Typography,
} from '@mui/material';
import CloseFullscreenIcon from '@mui/icons-material/CloseFullscreen';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import ContentPasteIcon from '@mui/icons-material/ContentPaste';
import FitScreenIcon from '@mui/icons-material/FitScreen';
import FullscreenIcon from '@mui/icons-material/Fullscreen';
import KeyboardIcon from '@mui/icons-material/Keyboard';
import LockResetIcon from '@mui/icons-material/LockReset';
import OpenInFullIcon from '@mui/icons-material/OpenInFull';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { brandName } from '@/lib/brand';
import { useBrand } from './BrandProvider';
import { useNotify } from './Notify';
import ThemeToggle from './ThemeToggle';
import AiSidebar, { useAiAssistant } from './ai/AiSidebar';

interface DisplayInfo { i: number; name: string; w: number; h: number; primary: boolean; all?: boolean }
interface ScreenMsg { t: 'hello' | 'screen'; w: number; h: number; display: number; displays: DisplayInfo[]; host?: string; user?: string }
// info: code (agents from this version on) is translated here; msg is the agent's own text.
type AgentMsg = ScreenMsg | { t: 'clip'; text: string } | { t: 'info'; msg: string; code?: string; vars?: Record<string, string> };

type KeyboardLock = { keyboard?: { lock?: () => Promise<void> } };

/** Screen number as Windows shows it (\\.\DISPLAY2 -> 2), falling back to the list position. */
function screenNumber(d: DisplayInfo): number {
  const m = /DISPLAY(\d+)$/i.exec(d.name ?? '');
  return m ? Number(m[1]) : d.i + 1;
}

function ToolButton({ label, disabled, onClick, children }: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Tooltip title={label}>
      <span>
        <IconButton color="inherit" size="small" onClick={onClick} disabled={disabled}>{children}</IconButton>
      </span>
    </Tooltip>
  );
}

/**
 * Remote screen viewer. Protocol (via the relay, see agent/server/stream.go):
 * binary frames [u8 1][u16 n] n × [u16 x][u16 y][u16 w][u16 h][u32 len][JPEG],
 * JSON control messages both ways.
 */
export default function Viewer() {
  const brand = useBrand();
  const { t } = useTranslation();
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const session = useRef<{ sid: string | null; name: string } | null>(null);
  const rt = useRef({
    live: false, userClosed: false, w: 0, h: 0, frames: 0, bytes: 0,
    drawChain: Promise.resolve() as Promise<unknown>,
    pressed: new Set<string>(),
    pendingMove: null as { x: number; y: number } | null,
    moveTimer: 0,
    wheel: { dx: 0, dy: 0, timer: 0 },
  });

  const [phase, setPhase] = useState<'connecting' | 'live' | 'ended'>('connecting');
  const [endMsg, setEndMsg] = useState('');
  const [title, setTitle] = useState('');
  const [sessionId, setSessionId] = useState<string | null>(null);
  const [displays, setDisplays] = useState<DisplayInfo[]>([]);
  const [display, setDisplay] = useState(0);
  const [quality, setQuality] = useState(65);
  const [fit, setFit] = useState(true);
  const [stat, setStat] = useState('');
  const [remoteClip, setRemoteClip] = useState('');
  const [typeOpen, setTypeOpen] = useState(false);
  const [typeText, setTypeText] = useState('');
  const [fullscreen, setFullscreen] = useState(false);

  const send = useCallback((obj: object) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(obj));
  }, []);

  const notify = useNotify();
  const flash = notify;

  const releaseKeys = useCallback(() => {
    for (const c of rt.current.pressed) send({ t: 'key', c, d: false });
    rt.current.pressed.clear();
  }, [send]);

  useEffect(() => {
    if (!session.current) {
      const p = new URLSearchParams(window.location.hash.slice(1));
      session.current = { sid: p.get('sid'), name: p.get('name') || t('viewer.remoteComputer') };
      window.history.replaceState(null, '', '/viewer'); // keep the session id out of history
    }
    const { sid, name } = session.current;
    setTitle(name);
    setSessionId(sid);
    if (!sid) {
      setEndMsg(t('viewer.noSession'));
      setPhase('ended');
      return;
    }
    const r = rt.current;
    const canvas = canvasRef.current!;
    const ctx = canvas.getContext('2d', { alpha: false })!;

    const setScreen = (m: ScreenMsg) => {
      r.w = m.w;
      r.h = m.h;
      canvas.width = m.w;
      canvas.height = m.h;
      setDisplays(m.displays ?? []);
      setDisplay(m.display ?? 0);
    };

    const onFrame = (buf: ArrayBuffer) => {
      r.bytes += buf.byteLength;
      const dv = new DataView(buf);
      if (dv.getUint8(0) !== 1) return;
      const n = dv.getUint16(1, true);
      const rects: { x: number; y: number; blob: Blob }[] = [];
      let off = 3;
      for (let i = 0; i < n; i++) {
        const x = dv.getUint16(off, true);
        const y = dv.getUint16(off + 2, true);
        const len = dv.getUint32(off + 8, true);
        off += 12;
        rects.push({ x, y, blob: new Blob([new Uint8Array(buf, off, len)], { type: 'image/jpeg' }) });
        off += len;
      }
      // Decode in parallel, draw strictly in order, then ack for flow control.
      const decoded = Promise.all(rects.map((rc) => createImageBitmap(rc.blob)));
      r.drawChain = r.drawChain
        .then(() => decoded)
        .then((bmps) => {
          bmps.forEach((b, i) => { ctx.drawImage(b, rects[i].x, rects[i].y); b.close(); });
          r.frames++;
        })
        .catch((e) => console.error('frame', e))
        .finally(() => send({ t: 'ack' }));
    };

    const onText = (m: AgentMsg) => {
      switch (m.t) {
        case 'hello':
          setScreen(m);
          r.live = true;
          setPhase('live');
          if (m.user) setTitle(`${name} · ${m.user}`);
          canvas.focus();
          break;
        case 'screen':
          setScreen(m);
          break;
        case 'clip':
          setRemoteClip(m.text || '');
          if (m.text && document.hasFocus()) {
            navigator.clipboard?.writeText(m.text).then(() => flash(t('viewer.remoteClipCopied'), 'success'), () => {});
          }
          break;
        case 'info':
          flash(m.code ? t(`viewer.agent.${m.code}`, { ...m.vars, defaultValue: m.msg }) : m.msg, 'info');
          break;
      }
    };

    // Deferred so React StrictMode's mount/unmount/mount in development does
    // not open (and immediately close) a first connection, which would end
    // the session on the relay.
    const startTimer = window.setTimeout(() => {
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const ws = new WebSocket(`${proto}//${window.location.host}/ws/viewer?sid=${encodeURIComponent(sid)}`);
      ws.binaryType = 'arraybuffer';
      wsRef.current = ws;
      ws.onopen = () => send({ t: 'hi' });
      ws.onmessage = (ev) => {
        if (typeof ev.data === 'string') {
          try { onText(JSON.parse(ev.data) as AgentMsg); } catch (e) { console.error(e); }
        } else {
          onFrame(ev.data as ArrayBuffer);
        }
      };
      ws.onclose = (ev) => {
        r.live = false;
        if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
        let msg = r.userClosed ? t('viewer.youEnded') : t('viewer.ended');
        if (!r.userClosed && ev.reason && ev.reason !== 'session ended') msg += ` (${ev.reason})`;
        setEndMsg(`${msg} ${t('viewer.startNew')}`);
        setPhase('ended');
      };
    }, 0);

    const statTimer = window.setInterval(() => {
      if (r.live) setStat(`${r.frames} fps · ${Math.round((r.bytes * 8) / 1000)} kbit/s · ${r.w}×${r.h}`);
      r.frames = 0;
      r.bytes = 0;
    }, 1000);

    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      if (!r.live) return;
      const k = e.deltaMode === 1 ? 40 : e.deltaMode === 2 ? 800 : 1;
      r.wheel.dy += -e.deltaY * k * 1.2;
      r.wheel.dx += e.deltaX * k * 1.2;
      if (!r.wheel.timer) {
        r.wheel.timer = window.setTimeout(() => {
          const dy = Math.max(-2400, Math.min(2400, Math.round(r.wheel.dy)));
          const dx = Math.max(-2400, Math.min(2400, Math.round(r.wheel.dx)));
          if (dy || dx) send({ t: 'wh', dy, dx });
          r.wheel = { dx: 0, dy: 0, timer: 0 };
        }, 30);
      }
    };
    canvas.addEventListener('wheel', onWheel, { passive: false });
    const onBlur = () => releaseKeys();
    const onFs = () => setFullscreen(!!document.fullscreenElement);
    window.addEventListener('blur', onBlur);
    document.addEventListener('fullscreenchange', onFs);

    return () => {
      window.clearTimeout(startTimer);
      window.clearInterval(statTimer);
      canvas.removeEventListener('wheel', onWheel);
      window.removeEventListener('blur', onBlur);
      document.removeEventListener('fullscreenchange', onFs);
      wsRef.current?.close(1000);
      wsRef.current = null;
    };
  }, [send, flash, releaseKeys, t]);

  const pos = (e: PointerEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current!;
    const b = canvas.getBoundingClientRect();
    const r = rt.current;
    const x = Math.round(((e.clientX - b.left) * canvas.width) / b.width);
    const y = Math.round(((e.clientY - b.top) * canvas.height) / b.height);
    return { x: Math.max(0, Math.min(r.w - 1, x)), y: Math.max(0, Math.min(r.h - 1, y)) };
  };

  const onPointerMove = (e: PointerEvent<HTMLCanvasElement>) => {
    const r = rt.current;
    if (!r.live) return;
    r.pendingMove = pos(e);
    if (!r.moveTimer) {
      r.moveTimer = window.setTimeout(() => {
        r.moveTimer = 0;
        if (r.pendingMove) send({ t: 'mm', ...r.pendingMove });
        r.pendingMove = null;
      }, 15);
    }
  };

  const onPointerButton = (e: PointerEvent<HTMLCanvasElement>, down: boolean) => {
    if (!rt.current.live) return;
    e.preventDefault();
    if (down) {
      canvasRef.current?.focus();
      canvasRef.current?.setPointerCapture(e.pointerId);
    }
    rt.current.pendingMove = null;
    send({ t: 'mb', ...pos(e), b: e.button, d: down });
  };

  // Physical key codes are sent so the remote keyboard layout picks the character.
  const onKey = (e: KeyboardEvent<HTMLCanvasElement>, down: boolean) => {
    if (!rt.current.live || !e.code) return;
    e.preventDefault();
    if (down) rt.current.pressed.add(e.code);
    else rt.current.pressed.delete(e.code);
    send({ t: 'key', c: e.code, d: down });
  };

  const readLocalClipboard = async (): Promise<string | null> => {
    try {
      return await navigator.clipboard.readText();
    } catch {
      return null; // permission denied or not a secure context
    }
  };

  const pasteToRemote = async () => {
    const text = await readLocalClipboard();
    if (text === null) {
      flash(t('viewer.clipboardBlocked'), 'warning');
    } else if (text) {
      send({ t: 'clip', text });
      flash(t('viewer.clipboardSent'), 'success');
    }
    canvasRef.current?.focus();
  };

  const toggleFullscreen = async () => {
    if (document.fullscreenElement) {
      await document.exitFullscreen();
    } else {
      await document.documentElement.requestFullscreen();
      // Lets Win, Alt+Tab and Esc reach the remote computer (Chrome/Edge).
      (navigator as Navigator & KeyboardLock).keyboard?.lock?.().catch(() => {});
    }
    canvasRef.current?.focus();
  };

  const disconnect = () => {
    rt.current.userClosed = true;
    releaseKeys();
    wsRef.current?.close(1000, 'technician disconnected');
  };

  const live = phase === 'live';
  const ai = useAiAssistant(sessionId);

  useEffect(() => {
    if (title) document.title = `${title} - ${brandName(brand)}`;
  }, [title, brand]);

  // The current remote frame for the AI assistant (only when the technician attaches it).
  const captureFrame = () => {
    const canvas = canvasRef.current;
    if (!rt.current.live || !canvas || canvas.width < 2) return null;
    const scale = Math.min(1, 1600 / canvas.width);
    const out = document.createElement('canvas');
    out.width = Math.round(canvas.width * scale);
    out.height = Math.round(canvas.height * scale);
    out.getContext('2d')?.drawImage(canvas, 0, 0, out.width, out.height);
    return out.toDataURL('image/jpeg', 0.8);
  };

  return (
    <Box sx={{ height: '100vh', display: 'flex', flexDirection: 'column', bgcolor: 'background.default', color: 'text.primary' }}>
      <AppBar position="static" color="inherit" elevation={0} sx={{ borderBottom: 1, borderBottomColor: 'divider' }}>
        <Toolbar variant="dense" sx={{ gap: 1, flexWrap: 'wrap', py: 0.5 }}>
          <Typography variant="subtitle1" sx={{ fontWeight: 600, mr: 1 }} noWrap>{title}</Typography>
          {displays.length > 1 && (
            <ToggleButtonGroup size="small" exclusive value={display} disabled={!live}
              onChange={(_, v: number | null) => { if (v !== null) send({ t: 'display', i: v }); canvasRef.current?.focus(); }}
              sx={{ '& .MuiToggleButton-root': { py: 0.25, px: 1.25, fontSize: 13 },
                '& .Mui-selected': { color: '#fff !important', bgcolor: 'primary.main' } }}>
              {[...displays].sort((a, b) => Number(!!a.all) - Number(!!b.all) || screenNumber(a) - screenNumber(b)).map((d) => (
                <ToggleButton key={d.i} value={d.i} title={`${d.w}×${d.h}${d.primary ? ` – ${t('viewer.primaryScreen')}` : ''}`}>
                  {d.all ? t('viewer.allScreens') : t('viewer.screen', { n: screenNumber(d) })}
                </ToggleButton>
              ))}
            </ToggleButtonGroup>
          )}
          <Select size="small" value={quality} disabled={!live}
            onChange={(e) => { const v = Number(e.target.value); setQuality(v); send({ t: 'q', v }); canvasRef.current?.focus(); }}
            sx={{ fontSize: 13 }}>
            <MenuItem value={40}>{t('viewer.qualityLow')}</MenuItem>
            <MenuItem value={65}>{t('viewer.qualityBalanced')}</MenuItem>
            <MenuItem value={85}>{t('viewer.qualityHigh')}</MenuItem>
          </Select>
          <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />
          <ToolButton label={fit ? t('viewer.actualSize') : t('viewer.fit')} onClick={() => setFit(!fit)}>
            {fit ? <OpenInFullIcon fontSize="small" /> : <FitScreenIcon fontSize="small" />}
          </ToolButton>
          <ToolButton label={t('viewer.cad')} disabled={!live} onClick={() => send({ t: 'cad' })}>
            <LockResetIcon fontSize="small" />
          </ToolButton>
          <ToolButton label={t('viewer.paste')} disabled={!live} onClick={pasteToRemote}>
            <ContentPasteIcon fontSize="small" />
          </ToolButton>
          <ToolButton label={t('viewer.typeText')} disabled={!live} onClick={async () => {
            setTypeText((await readLocalClipboard()) ?? '');
            setTypeOpen(true);
          }}>
            <KeyboardIcon fontSize="small" />
          </ToolButton>
          <ToolButton label={t('viewer.copyRemote')} disabled={!live || !remoteClip} onClick={() => {
            navigator.clipboard.writeText(remoteClip).then(() => flash(t('viewer.remoteCopied'), 'success'), () => flash(t('viewer.copyFailed'), 'error'));
          }}>
            <ContentCopyIcon fontSize="small" />
          </ToolButton>
          <ToolButton label={fullscreen ? t('viewer.exitFullscreen') : t('viewer.fullscreen')} onClick={toggleFullscreen}>
            {fullscreen ? <CloseFullscreenIcon fontSize="small" /> : <FullscreenIcon fontSize="small" />}
          </ToolButton>
          {ai.available && (
            <ToolButton label={ai.open ? t('ai.hide') : t('ai.title')} onClick={() => ai.setOpen(!ai.open)}>
              <SmartToyIcon fontSize="small" color={ai.open ? 'primary' : 'inherit'} />
            </ToolButton>
          )}
          <Box sx={{ flex: 1 }} />
          <Typography variant="caption" sx={{ color: 'text.secondary', fontVariantNumeric: 'tabular-nums' }}>
            {stat}
          </Typography>
          <ThemeToggle />
          <Button variant="contained" color="error" size="small" onClick={disconnect} disabled={!live}>{t('viewer.disconnect')}</Button>
        </Toolbar>
      </AppBar>

      <Box sx={{ flex: 1, minHeight: 0, display: 'flex' }}>
      <Box sx={{
        flex: 1, minHeight: 0, minWidth: 0, overflow: 'auto', position: 'relative', display: 'flex',
        alignItems: fit ? 'center' : 'flex-start', justifyContent: fit ? 'center' : 'flex-start',
      }}>
        <canvas
          ref={canvasRef} width={1} height={1} tabIndex={0}
          style={{ display: 'block', background: '#000', outline: 'none', ...(fit ? { maxWidth: '100%', maxHeight: '100%' } : {}) }}
          onPointerMove={onPointerMove}
          onPointerDown={(e) => onPointerButton(e, true)}
          onPointerUp={(e) => onPointerButton(e, false)}
          onContextMenu={(e) => e.preventDefault()}
          onKeyDown={(e) => onKey(e, true)}
          onKeyUp={(e) => onKey(e, false)}
          onBlur={releaseKeys}
        />
        {phase !== 'live' && (
          <Box sx={{
            position: 'absolute', inset: 0, display: 'flex', flexDirection: 'column', gap: 2, p: 3,
            alignItems: 'center', justifyContent: 'center', textAlign: 'center', bgcolor: 'rgba(var(--mui-palette-background-defaultChannel) / 0.88)',
          }}>
            {phase === 'connecting' && <CircularProgress />}
            <Typography variant="h6">{phase === 'connecting' ? t('connect.connecting') : endMsg}</Typography>
            {phase === 'ended' && <Button variant="contained" onClick={() => window.close()}>{t('viewer.closeWindow')}</Button>}
          </Box>
        )}
      </Box>
      <AiSidebar ai={ai} capture={captureFrame} />
      </Box>

      <Dialog open={typeOpen} onClose={() => setTypeOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('viewer.typeTitle')}</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth multiline minRows={3} value={typeText} onChange={(e) => setTypeText(e.target.value)}
            helperText={t('viewer.typeHelp')} sx={{ mt: 1 }} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setTypeOpen(false)}>{t('common.cancel')}</Button>
          <Button variant="contained" disabled={!typeText} onClick={() => {
            send({ t: 'type', text: typeText });
            setTypeOpen(false);
            window.setTimeout(() => canvasRef.current?.focus(), 0);
          }}>{t('viewer.type')}</Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
}
