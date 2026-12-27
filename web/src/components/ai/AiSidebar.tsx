'use client';
import { Box } from '@mui/material';
import { useCallback, useEffect, useState, type PointerEvent } from 'react';
import { useTranslation } from 'react-i18next';
import type { AiConfig } from '@/app/api/ai/config/route';
import AiChatPanel from './AiChatPanel';

const OPEN_KEY = 'hoppa-ai-open';
const WIDTH_KEY = 'hoppa-ai-width';
const MIN_WIDTH = 300;
const MAX_WIDTH = 720;

function stored(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function store(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Private windows may refuse storage; the panel then just forgets its state.
  }
}

/**
 * AI assistant availability for the viewer. /api/ai/config answers only when
 * the assistant is switched on and the technician's role may use it, so without that
 * nothing about the assistant is shown.
 */
export function useAiAssistant(sessionId: string | null) {
  const [config, setConfig] = useState<AiConfig | null>(null);
  const [open, setOpenState] = useState(false);
  const [width, setWidth] = useState(380);

  useEffect(() => {
    fetch('/api/ai/config', { cache: 'no-store' })
      .then((r) => (r.ok ? (r.json() as Promise<AiConfig>) : null))
      .then((c) => {
        if (!c?.models.length) return;
        setConfig(c);
        setOpenState(stored(OPEN_KEY) === '1');
        const w = Number(stored(WIDTH_KEY));
        if (w >= MIN_WIDTH && w <= MAX_WIDTH) setWidth(w);
      }, () => {});
  }, []);

  const setOpen = useCallback((v: boolean) => {
    setOpenState(v);
    store(OPEN_KEY, v ? '1' : '0');
  }, []);

  return { available: !!config, config, sessionId, open: !!config && open, setOpen, width, setWidth };
}

export type AiAssistant = ReturnType<typeof useAiAssistant>;

/** The resizable chat column to the right of the remote screen. */
export default function AiSidebar({ ai, capture }: { ai: AiAssistant; capture?: () => string | null }) {
  const { t } = useTranslation();
  const startResize = (e: PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const handle = e.currentTarget;
    handle.setPointerCapture(e.pointerId);
    let last = ai.width;
    const move = (ev: globalThis.PointerEvent) => {
      last = Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, window.innerWidth - ev.clientX));
      ai.setWidth(last);
    };
    const up = () => {
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      store(WIDTH_KEY, String(last));
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
  };

  if (!ai.config || !ai.open) return null;
  return (
    <Box sx={{ width: ai.width, flexShrink: 0, position: 'relative', borderLeft: 1, borderColor: 'divider', minHeight: 0 }}>
      <Box
        onPointerDown={startResize} role="separator" aria-orientation="vertical" aria-label={t('ai.resize')}
        sx={{
          position: 'absolute', left: -3, top: 0, bottom: 0, width: 6, cursor: 'col-resize', zIndex: 1,
          '&:hover': { bgcolor: 'primary.main', opacity: 0.4 },
        }}
      />
      <AiChatPanel config={ai.config} sessionId={ai.sessionId} onClose={() => ai.setOpen(false)}
        capture={ai.config.screenshots ? capture : undefined} />
    </Box>
  );
}
