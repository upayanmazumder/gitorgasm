import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';
import { expect, vi } from 'vitest';

import { api } from '@/api';
import { SignInProvider } from '@/components/auth';
import { TooltipProvider } from '@/components/ui';

import type { Capability, Operation, TargetResult } from '../data';
import { PeopleView } from '../people-view';

export const actor = { github_id: 7, login: 'Owner' };

export const capability: Capability = {
  organization: 'acme',
  actor,
  can_manage: true,
  reason: null,
  max_batch_size: 50,
};

// Receipt IDs are 43 URL-safe characters.
export const receiptId = (n: number) => `receipt${n}`.padEnd(43, 'x');

interface OperationOverrides extends Omit<Partial<Operation>, 'results'> {
  results?: (Pick<TargetResult, 'status'> & Partial<TargetResult>)[];
}

export function operation({
  results = [
    { login: 'alice', status: 'queued' },
    { login: 'bob', status: 'queued' },
  ],
  ...overrides
}: OperationOverrides = {}): Operation {
  return {
    id: receiptId(1),
    kind: 'invite',
    mode: 'execute',
    plan_of: null,
    plan_expires_at: null,
    cancel_requested_at: null,
    payload: {},
    status: 'queued',
    team_slug: null,
    role: null,
    target_count: 2,
    created_at: '2026-11-03T10:00:00Z',
    completed_at: null,
    ...overrides,
    results: results.map(result => ({
      target_kind: 'login',
      target_ref: result.login?.toLowerCase() ?? '',
      login: null,
      predicted_status: null,
      predicted_code: null,
      result_id: null,
      result_slug: null,
      code: null,
      message: null,
      ...result,
    })),
  };
}

export interface Call {
  method: string;
  route: string;
  params: Record<string, string | number | undefined>;
  headers: Record<string, string>;
  data: unknown;
}

type Handler = (call: Call) => unknown;

const emptyState = {
  last_started_at: null,
  last_succeeded_at: null,
  last_finished_at: null,
  last_error_code: null,
};

export function pageOf(items: number) {
  return {
    page: { page: 1, per_page: 25, total_items: items, total_pages: items ? 1 : 0 },
  };
}

export function peoplePage(items: number) {
  return { ...pageOf(items), state: emptyState };
}

const defaults: Record<string, Handler> = {
  'GET /': () => ({ data: capability }),
  'GET /operations': () => ({ data: [], ...pageOf(0) }),
  'GET /teams': () => ({
    data: [{ id: 1, name: 'Platform', slug: 'platform' }],
    next_cursor: null,
  }),
  'GET /members': () => ({ data: [], ...peoplePage(0) }),
  'GET /invitations': () => ({ data: [], ...peoplePage(0) }),
  'GET /audit': () => ({ data: [], ...pageOf(0) }),
};

function describeCall(config: {
  url?: string;
  method?: string;
  params?: unknown;
  headers?: unknown;
  data?: unknown;
}): Call {
  const suffix = (config.url ?? '').split('/administration')[1] ?? '';
  const route = suffix.replace(/^\/operations\/[^/]+(?=\/|$)/, '/operations/:id') || '/';
  return {
    method: (config.method ?? 'get').toUpperCase(),
    route,
    params: (config.params ?? {}) as Call['params'],
    headers: (config.headers ?? {}) as Call['headers'],
    data: config.data,
  };
}

// Routes are "METHOD /suffix" under /administration. A handler returns the body or throws an ApiError.
export function mockApi(routes: Record<string, Handler> = {}) {
  const calls: Call[] = [];
  const table = { ...defaults, ...routes };
  vi.spyOn(api, 'request').mockImplementation(async config => {
    const call = describeCall(config);
    const version = call.route.startsWith('/operations') ? 'v2' : 'v1';
    if (!config.url?.startsWith(`/${version}/organizations/acme/administration`)) {
      throw new Error(`Unexpected administration API version: ${config.url}`);
    }
    calls.push(call);
    const handler = table[`${call.method} ${call.route}`];
    if (!handler) throw new Error(`Unhandled ${call.method} ${call.route}`);
    return { data: await handler(call), status: 200 } as never;
  });
  return {
    calls,
    to: (method: string, route: string) =>
      calls.filter(call => call.method === method && call.route === route),
  };
}

interface Options {
  search?: string;
  onUrlUpdate?: OnUrlUpdateFunction;
  advanceTimers?: (ms: number) => void;
}

export function renderPeople({ search = '', onUrlUpdate, advanceTimers }: Options = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const user = advanceTimers ? userEvent.setup({ advanceTimers }) : userEvent.setup();
  render(
    <NuqsTestingAdapter searchParams={search} onUrlUpdate={onUrlUpdate} hasMemory>
      <QueryClientProvider client={client}>
        <SignInProvider>
          <TooltipProvider>
            <PeopleView login="acme" />
          </TooltipProvider>
        </SignInProvider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
  return { user, client };
}

// Changes are drafted in the "New change" sheet; open it unless it is already showing.
export async function openChange(user: UserEvent) {
  if (screen.queryByRole('dialog')) return;
  // The disabled variant stays focusable (aria-disabled), so wait for the enabled button itself.
  const button = await waitFor(() => {
    const found = screen.getByRole('button', { name: 'New change' });
    expect(found).not.toHaveAttribute('aria-disabled', 'true');
    return found;
  });
  await user.click(button);
  await screen.findByRole('dialog');
}

export async function choose(user: UserEvent, radio: string) {
  await openChange(user);
  await user.click(await screen.findByRole('radio', { name: radio }));
}

export async function paste(user: UserEvent, usernames: string) {
  await choose(user, 'Paste or import');
  await user.type(screen.getByRole('textbox', { name: 'Usernames' }), usernames);
  await user.click(screen.getByRole('button', { name: 'Add usernames' }));
}

export async function review(user: UserEvent) {
  await user.click(screen.getByRole('button', { name: 'Review request' }));
  await screen.findByRole('heading', { name: 'Review request' });
}

// Base UI selects are listboxes, not native selects.
export async function selectOption(user: UserEvent, name: string, option: string) {
  await user.click(await screen.findByRole('combobox', { name }));
  await user.click(await screen.findByRole('option', { name: option }));
}

export async function upload(user: UserEvent, file: File) {
  await user.click(screen.getByRole('tab', { name: 'Upload' }));
  await user.upload(await screen.findByLabelText('CSV or JSON file'), file);
}
