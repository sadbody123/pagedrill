// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useReadingPreferences } from './useReadingPreferences';
afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.clear(); });
it('shares preferences across views and applies newer session values when storage becomes full', () => {
  const first = renderHook(() => useReadingPreferences()); const second = renderHook(() => useReadingPreferences());
  act(() => first.result.current.setFontSize(20));
  expect(second.result.current.fontSize).toBe(20);
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new DOMException('quota'); });
  act(() => first.result.current.setFontSize(22));
  expect(first.result.current.fontSize).toBe(22); expect(second.result.current.fontSize).toBe(22);
  act(() => second.result.current.setLineHeight(2));
  expect(first.result.current.lineHeight).toBe(2);
});
