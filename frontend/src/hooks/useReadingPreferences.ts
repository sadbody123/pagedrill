import { useMemo, useSyncExternalStore } from 'react';

const key = 'course:reading:v1';
const eventName = 'course:reading-preferences';
let fallback = '';
let pending = false;
type Preferences = { fontSize: number; lineHeight: number };
function snapshot() { if (pending) return fallback; try { return localStorage.getItem(key) ?? fallback; } catch { return fallback; } }
function parse(raw: string): Preferences {
  try {
    const value = JSON.parse(raw);
    return { fontSize: Math.min(26, Math.max(14, Number(value.fontSize) || 18)), lineHeight: Math.min(2.2, Math.max(1.5, Number(value.lineHeight) || 1.85)) };
  } catch { return { fontSize: 18, lineHeight: 1.85 }; }
}
function subscribe(notify: () => void) {
  window.addEventListener(eventName, notify);
  window.addEventListener('storage', notify);
  return () => { window.removeEventListener(eventName, notify); window.removeEventListener('storage', notify); };
}
function change(update: Partial<Preferences>) {
  fallback = JSON.stringify({ ...parse(snapshot()), ...update });
  try { localStorage.setItem(key, fallback); pending = false; } catch { pending = true; }
  window.dispatchEvent(new Event(eventName));
}
export function useReadingPreferences() {
  const raw = useSyncExternalStore(subscribe, snapshot, () => '');
  return useMemo(() => ({ ...parse(raw), setFontSize: (fontSize: number) => change({ fontSize }), setLineHeight: (lineHeight: number) => change({ lineHeight }) }), [raw]);
}
