import { useCallback, useEffect, useState } from 'react';

const memory = new Map<string, { value: string; saved: boolean }>();
const prefix = 'course:draft:v1:';

function read(key: string, initial: string) {
  const pending = memory.get(key);
  if (pending && !pending.saved) return pending;
  try {
    const raw = localStorage.getItem(prefix + key);
    if (raw) {
      const parsed: unknown = JSON.parse(raw);
      if (parsed && typeof parsed === 'object' && 'value' in parsed && typeof parsed.value === 'string') {
        return { value: parsed.value, saved: true };
      }
    }
    return { value: initial, saved: true };
  } catch {
    return { value: memory.get(key)?.value ?? initial, saved: false };
  }
}

/** Write on every edit so navigation never races a delayed autosave. */
export function useLocalDraft(key: string, initial = '') {
  const [state, setState] = useState(() => ({ key, ...read(key, initial) }));
  const current = state.key === key ? state : { key, ...read(key, initial) };
  useEffect(() => { setState({ key, ...read(key, initial) }); }, [key, initial]);
  const setValue = useCallback((value: string) => {
    let saved = false;
    try { localStorage.setItem(prefix + key, JSON.stringify({ version: 1, value })); saved = true; } catch { /* Keep the in-memory draft. */ }
    memory.set(key, { value, saved });
    setState({ key, value, saved });
  }, [key]);
  const clear = useCallback(() => {
    let saved = false;
    try { localStorage.removeItem(prefix + key); saved = true; } catch { /* Never remove another question's draft. */ }
    if (saved) memory.delete(key); else memory.set(key, { value: '', saved: false });
    setState({ key, value: '', saved });
  }, [key]);
  useEffect(() => {
    if (current.saved || !current.value) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [current.saved, current.value]);
  return { value: current.value, setValue, clear, saved: current.saved };
}
