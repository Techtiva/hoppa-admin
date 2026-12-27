'use client';
import { Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, TextField } from '@mui/material';
import { createContext, useCallback, useContext, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

export interface ConfirmOptions {
  title: string;
  message?: ReactNode;
  confirmText?: string;
  /** Red confirm button, for deleting and withdrawing. */
  danger?: boolean;
}

export interface PromptOptions {
  title: string;
  label: string;
  initial?: string;
  confirmText?: string;
  maxLength?: number;
}

type Request =
  | ({ kind: 'confirm'; resolve: (ok: boolean) => void } & ConfirmOptions)
  | ({ kind: 'prompt'; resolve: (value: string | null) => void } & PromptOptions);

interface DialogApi {
  confirm: (o: ConfirmOptions) => Promise<boolean>;
  prompt: (o: PromptOptions) => Promise<string | null>;
}

const DialogContext = createContext<DialogApi>({
  confirm: async () => false,
  prompt: async () => null,
});

/** Material UI replacements for window.confirm and window.prompt. */
export function DialogProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const [req, setReq] = useState<Request | null>(null);
  const [open, setOpen] = useState(false);
  const [value, setValue] = useState('');
  const settled = useRef(false);

  const confirm = useCallback((o: ConfirmOptions) => new Promise<boolean>((resolve) => {
    settled.current = false;
    setReq({ kind: 'confirm', resolve, ...o });
    setOpen(true);
  }), []);

  const prompt = useCallback((o: PromptOptions) => new Promise<string | null>((resolve) => {
    settled.current = false;
    setValue(o.initial ?? '');
    setReq({ kind: 'prompt', resolve, ...o });
    setOpen(true);
  }), []);

  const finish = (ok: boolean) => {
    if (!req || settled.current) return;
    settled.current = true;
    if (req.kind === 'confirm') req.resolve(ok);
    else req.resolve(ok && value.trim() ? value.trim() : null);
    setOpen(false);
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    finish(true);
  };

  return (
    <DialogContext.Provider value={{ confirm, prompt }}>
      {children}
      <Dialog open={open} onClose={() => finish(false)} maxWidth="xs" fullWidth
        slotProps={{ transition: { onExited: () => setReq(null) } }}>
        {req && (
          <form onSubmit={submit}>
            <DialogTitle>{req.title}</DialogTitle>
            <DialogContent>
              {req.kind === 'confirm' && req.message && <DialogContentText component="div">{req.message}</DialogContentText>}
              {req.kind === 'prompt' && (
                <TextField autoFocus fullWidth label={req.label} value={value} onChange={(e) => setValue(e.target.value)}
                  slotProps={{ htmlInput: { maxLength: req.maxLength ?? 128 } }} sx={{ mt: 1 }} />
              )}
            </DialogContent>
            <DialogActions>
              <Button onClick={() => finish(false)}>{t('common.cancel')}</Button>
              <Button type="submit" variant="contained" autoFocus={req.kind === 'confirm'}
                color={req.kind === 'confirm' && req.danger ? 'error' : 'primary'}
                disabled={req.kind === 'prompt' && !value.trim()}>
                {req.confirmText ?? (req.kind === 'prompt' ? t('common.save') : t('common.ok'))}
              </Button>
            </DialogActions>
          </form>
        )}
      </Dialog>
    </DialogContext.Provider>
  );
}

export const useConfirm = () => useContext(DialogContext).confirm;
export const usePrompt = () => useContext(DialogContext).prompt;
