import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { useBecame } from '../use-became';

describe('useBecame', () => {
  it('does not fire for a condition already true on mount', () => {
    const fn = vi.fn();
    const { rerender } = renderHook(({ on }) => useBecame(on, fn), { initialProps: { on: true } });
    rerender({ on: true });
    expect(fn).not.toHaveBeenCalled();
  });

  it('fires once per false to true transition', () => {
    const fn = vi.fn();
    const { rerender } = renderHook(({ on }) => useBecame(on, fn), { initialProps: { on: false } });
    rerender({ on: true });
    rerender({ on: true });
    expect(fn).toHaveBeenCalledTimes(1);
    rerender({ on: false });
    rerender({ on: true });
    expect(fn).toHaveBeenCalledTimes(2);
  });
});
