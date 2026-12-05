import type { ReactNode } from 'react';
import { act, renderHook } from '@testing-library/react';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';
import { describe, expect, it, vi } from 'vitest';

import { usePeopleTab } from '../people-tab';

describe('usePeopleTab', () => {
  it('clears paging, search, sort, and filters when the tab changes', async () => {
    const onUrlUpdate = vi.fn<OnUrlUpdateFunction>();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <NuqsTestingAdapter
        searchParams="?tab=members&page=3&q=al&per_page=50&sort=role&order=desc&role=admin&action=x"
        onUrlUpdate={onUrlUpdate}
        hasMemory
      >
        {children}
      </NuqsTestingAdapter>
    );
    const { result } = renderHook(() => usePeopleTab(), { wrapper });
    await act(async () => result.current[1]('audit'));
    const params = onUrlUpdate.mock.calls.at(-1)?.[0].searchParams;
    expect(params?.get('tab')).toBe('audit');
    for (const key of ['page', 'q', 'per_page', 'sort', 'order', 'role', 'action']) {
      expect(params?.has(key), key).toBe(false);
    }
  });
});
