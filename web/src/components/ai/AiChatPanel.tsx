'use client';
import {
  Alert, Box, Button, Divider, IconButton, ListItemText, Menu, MenuItem, Select, Stack, TextField, Tooltip, Typography,
} from '@mui/material';
import AddCommentIcon from '@mui/icons-material/AddCommentOutlined';
import CheckIcon from '@mui/icons-material/Check';
import CloseIcon from '@mui/icons-material/Close';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import HistoryIcon from '@mui/icons-material/History';
import ScreenshotIcon from '@mui/icons-material/ScreenshotMonitorOutlined';
import SendIcon from '@mui/icons-material/Send';
import StopIcon from '@mui/icons-material/StopCircleOutlined';
import { useChat } from '@ai-sdk/react';
import { DefaultChatTransport, generateId, type UIMessage } from 'ai';
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import type { AiConfig } from '@/app/api/ai/config/route';
import { useFormat, useLanguage } from '../I18nProvider';

interface Conversation { id: string; title: string; updated_at: string }

// Only the newest message goes to the server; it reads the earlier ones from
// its own store. Model and session come with each message (sendMessage body).
const transport = new DefaultChatTransport({
  api: '/api/ai/chat',
  prepareSendMessagesRequest: ({ messages, id, body }) => ({
    body: { ...body, id, message: messages[messages.length - 1] },
  }),
});

/** Errors from our route handlers arrive as the JSON body text. */
function errorText(e: Error, fallback: string): string {
  try {
    return (JSON.parse(e.message) as { error?: string }).error ?? e.message;
  } catch {
    return e.message || fallback;
  }
}

function text(m: UIMessage): string {
  return m.parts.map((p) => (p.type === 'text' ? p.text : '')).join('');
}

function CopyButton({ value, label }: { value: string; label: string }) {
  const { t } = useTranslation();
  const [done, setDone] = useState(false);
  return (
    <Tooltip title={done ? t('ai.copied') : label}>
      <IconButton size="small" aria-label={label} onClick={() => {
        navigator.clipboard.writeText(value).then(() => { setDone(true); setTimeout(() => setDone(false), 1500); }, () => {});
      }}>
        {done ? <CheckIcon sx={{ fontSize: 16 }} /> : <ContentCopyIcon sx={{ fontSize: 16 }} />}
      </IconButton>
    </Tooltip>
  );
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const { t } = useTranslation();
  const ref = useRef<HTMLPreElement>(null);
  const [code, setCode] = useState('');
  return (
    <Box sx={{ position: 'relative', my: 1 }} onMouseEnter={() => setCode(ref.current?.innerText ?? '')}>
      <Box component="pre" ref={ref} sx={{
        m: 0, p: 1.25, pr: 4.5, borderRadius: 1, overflowX: 'auto', fontSize: 12.5, lineHeight: 1.5,
        bgcolor: 'action.hover', border: 1, borderColor: 'divider', '& code': { fontFamily: 'Consolas, "Cascadia Mono", monospace' },
      }}>
        {children}
      </Box>
      <Box sx={{ position: 'absolute', top: 2, right: 2 }}><CopyButton value={code} label={t('ai.copyCode')} /></Box>
    </Box>
  );
}

function Markdown({ children }: { children: string }) {
  return (
    <Box sx={{
      fontSize: 14, lineHeight: 1.55, wordBreak: 'break-word',
      '& p': { my: 0.75 }, '& ul, & ol': { my: 0.75, pl: 2.5 }, '& li': { my: 0.25 },
      '& :not(pre) > code': { fontFamily: 'Consolas, monospace', fontSize: 12.5, px: 0.5, borderRadius: 0.5, bgcolor: 'action.hover' },
      '& table': { borderCollapse: 'collapse', my: 1 }, '& th, & td': { border: 1, borderColor: 'divider', px: 1, py: 0.5 },
      '& a': { color: 'primary.main' },
    }}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          pre: ({ children: c }) => <CodeBlock>{c}</CodeBlock>,
          a: ({ href, children: c }) => <a href={href} target="_blank" rel="noopener noreferrer">{c}</a>,
        }}
      >
        {children}
      </ReactMarkdown>
    </Box>
  );
}

/**
 * The technician's AI assistant beside the remote screen. Nothing from the
 * remote computer is sent, except a screenshot the technician attaches
 * (capture, only when screenshots are switched on and the role allows it). Conversations are
 * stored per technician on the server (see /api/ai/chat); screenshots are not.
 */
export default function AiChatPanel({ config, sessionId, onClose, capture }: {
  config: AiConfig;
  sessionId: string | null;
  onClose: () => void;
  capture?: () => string | null;
}) {
  const { t } = useTranslation();
  const fmt = useFormat();
  const language = useLanguage().current;
  const [model, setModel] = useState(config.default ?? config.models[0]?.id ?? '');
  const [chat, setChat] = useState<{ id: string; messages: UIMessage[] }>(() => ({ id: generateId(), messages: [] }));
  const [input, setInput] = useState('');
  const [shot, setShot] = useState<string | null>(null);
  const [history, setHistory] = useState<{ anchor: HTMLElement; items: Conversation[] } | null>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  const { messages, sendMessage, status, stop, error, clearError } = useChat({ id: chat.id, messages: chat.messages, transport });
  const busy = status === 'submitted' || status === 'streaming';

  useEffect(() => {
    listRef.current?.scrollTo({ top: listRef.current.scrollHeight });
  }, [messages, status]);

  const send = () => {
    const question = input.trim();
    if ((!question && !shot) || busy) return;
    clearError();
    const files = shot ? [{ type: 'file' as const, mediaType: 'image/jpeg', url: shot }] : undefined;
    sendMessage({ text: question, files }, { body: { model, sessionId, language: language.code } });
    setInput('');
    setShot(null);
  };

  const attachScreenshot = () => {
    const url = capture?.();
    if (url) setShot(url);
    inputRef.current?.focus();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      send();
    }
  };

  const newChat = () => {
    if (busy) stop();
    setChat({ id: generateId(), messages: [] });
    setInput('');
    setShot(null);
    inputRef.current?.focus();
  };

  const openHistory = async (anchor: HTMLElement) => {
    const res = await fetch('/api/ai/conversations', { cache: 'no-store' });
    setHistory({ anchor, items: res.ok ? ((await res.json()) as Conversation[]) : [] });
  };

  const openConversation = async (id: string) => {
    setHistory(null);
    const res = await fetch(`/api/ai/conversations/${id}`, { cache: 'no-store' });
    if (res.ok) setChat({ id, messages: (await res.json()) as UIMessage[] });
  };

  const modelLabel = config.models.find((m) => m.id === model)?.label ?? model;

  return (
    <Stack sx={{ height: '100%', minHeight: 0, bgcolor: 'background.paper' }}>
      <Stack direction="row" spacing={0.5} sx={{ px: 1.5, py: 1, alignItems: 'center', borderBottom: 1, borderColor: 'divider' }}>
        <Typography variant="subtitle2" sx={{ fontWeight: 700, flex: 1 }}>{t('ai.title')}</Typography>
        {config.models.length > 1 && (
          <Select size="small" value={model} onChange={(e) => setModel(e.target.value)} disabled={busy}
            sx={{ fontSize: 13, '& .MuiSelect-select': { py: 0.5 } }}>
            {config.models.map((m) => <MenuItem key={m.id} value={m.id}>{m.label}</MenuItem>)}
          </Select>
        )}
        <Tooltip title={t('ai.history')}>
          <IconButton size="small" onClick={(e) => openHistory(e.currentTarget)}><HistoryIcon fontSize="small" /></IconButton>
        </Tooltip>
        <Tooltip title={t('ai.newChat')}>
          <IconButton size="small" onClick={newChat}><AddCommentIcon fontSize="small" /></IconButton>
        </Tooltip>
        <Tooltip title={t('common.close')}>
          <IconButton size="small" onClick={onClose}><CloseIcon fontSize="small" /></IconButton>
        </Tooltip>
      </Stack>

      <Menu anchorEl={history?.anchor} open={!!history} onClose={() => setHistory(null)}
        slotProps={{ paper: { sx: { width: 320, maxHeight: 420 } } }}>
        {history?.items.length === 0 && <MenuItem disabled>{t('ai.noHistory')}</MenuItem>}
        {history?.items.map((c) => (
          <MenuItem key={c.id} selected={c.id === chat.id} onClick={() => openConversation(c.id)}>
            <ListItemText primary={c.title || t('ai.untitled')} secondary={fmt.dateTime(c.updated_at)}
              slotProps={{ primary: { noWrap: true, sx: { fontSize: 14 } } }} />
          </MenuItem>
        ))}
      </Menu>

      <Box ref={listRef} sx={{ flex: 1, minHeight: 0, overflowY: 'auto', px: 1.5, py: 1.5 }}>
        {messages.length === 0 && (
          <Stack spacing={1.5} sx={{ color: 'text.secondary', fontSize: 14, mt: 2 }}>
            <Typography variant="body2">{t('ai.intro')}</Typography>
            <Alert severity="warning" variant="outlined" sx={{ fontSize: 13 }}>
              {t('ai.privacy', { model: modelLabel })}
            </Alert>
          </Stack>
        )}
        <Stack spacing={1.5}>
          {messages.map((m) => (m.role === 'user' ? (
            <Box key={m.id} sx={{
              alignSelf: 'flex-end', maxWidth: '88%', px: 1.5, py: 1, borderRadius: 2, borderBottomRightRadius: 4,
              bgcolor: 'primary.main', color: 'primary.contrastText', fontSize: 14, whiteSpace: 'pre-wrap', wordBreak: 'break-word',
            }}>
              {m.parts.map((p, i) => (p.type === 'file' && p.mediaType.startsWith('image/') ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img key={i} src={p.url} alt={t('ai.screenshot')} style={{ display: 'block', maxWidth: '100%', borderRadius: 4, marginBottom: 6 }} />
              ) : null))}
              {text(m)}
            </Box>
          ) : (
            <Box key={m.id} sx={{ position: 'relative', pr: 3 }}>
              <Markdown>{text(m)}</Markdown>
              {!busy && text(m) && (
                <Box sx={{ position: 'absolute', top: 0, right: -6 }}><CopyButton value={text(m)} label={t('ai.copyAnswer')} /></Box>
              )}
            </Box>
          )))}
          {status === 'submitted' && <Typography variant="body2" color="text.secondary">{t('ai.thinking')}</Typography>}
          {error && <Alert severity="error" sx={{ fontSize: 13 }}>{errorText(error, t('common.genericError'))}</Alert>}
        </Stack>
      </Box>

      <Divider />
      <Box sx={{ p: 1.25 }}>
        {shot && (
          <Stack direction="row" spacing={1} sx={{ mb: 1, alignItems: 'flex-start' }}>
            <Box sx={{ position: 'relative', flexShrink: 0 }}>
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img src={shot} alt={t('ai.screenshotAttached')} style={{ display: 'block', width: 120, borderRadius: 4, border: '1px solid rgba(127,127,127,.4)' }} />
              <IconButton size="small" aria-label={t('ai.removeScreenshot')} onClick={() => setShot(null)}
                sx={{ position: 'absolute', top: -10, right: -10, bgcolor: 'background.paper', boxShadow: 1, '&:hover': { bgcolor: 'background.paper' } }}>
                <CloseIcon sx={{ fontSize: 14 }} />
              </IconButton>
            </Box>
            <Typography variant="caption" color="warning.main" sx={{ lineHeight: 1.4 }}>
              {t('ai.screenshotWarning', { model: modelLabel })}
            </Typography>
          </Stack>
        )}
        <TextField
          inputRef={inputRef} fullWidth multiline maxRows={6} size="small" placeholder={t('ai.placeholder')} value={input}
          onChange={(e) => setInput(e.target.value)} onKeyDown={onKeyDown}
          slotProps={{ htmlInput: { maxLength: 8000, 'aria-label': t('ai.inputLabel') } }}
        />
        <Stack direction="row" sx={{ mt: 0.75, alignItems: 'center' }}>
          {capture && (
            <Tooltip title={t('ai.attachScreenshot')}>
              <span>
                <IconButton size="small" onClick={attachScreenshot} disabled={busy} aria-label={t('ai.attach')} sx={{ mr: 0.5 }}>
                  <ScreenshotIcon fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          )}
          <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{t('ai.enterHint')}</Typography>
          {busy ? (
            <Button size="small" startIcon={<StopIcon />} onClick={stop}>{t('ai.stop')}</Button>
          ) : (
            <Button size="small" variant="contained" endIcon={<SendIcon />} onClick={send} disabled={!input.trim() && !shot}>{t('notices.send')}</Button>
          )}
        </Stack>
      </Box>
    </Stack>
  );
}
