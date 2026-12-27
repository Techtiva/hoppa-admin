import { core } from './api';

/**
 * Opens the viewer for a device. The window is opened synchronously, inside
 * the click/submit handler, so popup blockers allow it, and pointed at the
 * session once the agent has accepted the PIN. Returns an error message, or
 * null on success.
 */
export async function openViewer(deviceId: string, pin: string, title: string, connecting: string): Promise<string | null> {
  const win = window.open('', '_blank');
  if (win) {
    win.document.title = connecting;
    win.document.body.style.cssText =
      'background:#121212;color:#eee;font:16px system-ui;display:flex;align-items:center;justify-content:center;height:100vh;margin:0';
    win.document.body.textContent = `${connecting} ${title}`;
  }
  try {
    const { sid } = await core.connect(deviceId, pin);
    const url = `/viewer#sid=${encodeURIComponent(sid)}&name=${encodeURIComponent(title)}`;
    if (win) win.location.href = url;
    // Popup blocked: open the viewer in this tab; a full load is needed to start a clean session.
    // eslint-disable-next-line @next/next/no-location-assign-relative-destination
    else window.location.href = url;
    return null;
  } catch (e) {
    win?.close();
    return e instanceof Error ? e.message : String(e);
  }
}
