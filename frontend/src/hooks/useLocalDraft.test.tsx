// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useLocalDraft } from './useLocalDraft';

afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.clear(); });
describe('local drafts', () => {
  it('restores immediate edits and isolates questions and package versions', () => {
    const hook = renderHook(({ id }) => useLocalDraft(id), { initialProps: { id: 'pack-a:pretest:q1' } });
    act(() => hook.result.current.setValue('SELECT name FROM people'));
    hook.rerender({ id: 'pack-a:pretest:q2' }); expect(hook.result.current.value).toBe('');
    act(() => hook.result.current.setValue('SELECT score FROM people'));
    hook.rerender({ id: 'pack-a:pretest:q1' }); expect(hook.result.current.value).toBe('SELECT name FROM people');
    hook.unmount();
    const restored = renderHook(() => useLocalDraft('pack-a:pretest:q1')); expect(restored.result.current.value).toBe('SELECT name FROM people');
    act(() => restored.result.current.clear()); expect(localStorage.getItem('course:draft:v1:pack-a:pretest:q1')).toBeNull();
    expect(localStorage.getItem('course:draft:v1:pack-a:pretest:q2')).toContain('SELECT score');
  });
  it('keeps an honest in-memory draft when browser storage refuses writes', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new DOMException('quota'); });
    const hook = renderHook(() => useLocalDraft('quota-draft'));
    act(() => hook.result.current.setValue('SELECT 42'));
    expect(hook.result.current.saved).toBe(false); hook.unmount();
    const restored = renderHook(() => useLocalDraft('quota-draft'));
    expect(restored.result.current.value).toBe('SELECT 42'); expect(restored.result.current.saved).toBe(false);
  });
  it('never replaces a newer unsaved edit with an older persisted value or revives a cleared draft', () => {
    const hook = renderHook(() => useLocalDraft('older-persisted'));
    act(() => hook.result.current.setValue('SELECT old'));
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new DOMException('quota'); });
    act(() => hook.result.current.setValue('SELECT new')); hook.unmount();
    const restored = renderHook(() => useLocalDraft('older-persisted'));
    expect(restored.result.current.value).toBe('SELECT new');
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => { throw new DOMException('blocked'); });
    act(() => restored.result.current.clear()); restored.unmount();
    const cleared = renderHook(() => useLocalDraft('older-persisted'));
    expect(cleared.result.current.value).toBe(''); expect(cleared.result.current.saved).toBe(false);
  });
});
