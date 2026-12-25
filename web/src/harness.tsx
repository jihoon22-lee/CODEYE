import { act, fireEvent, render, screen } from '@testing-library/react';
import { vi } from 'vitest';
import { App } from './App';
import { createApi, type EventSourceFactory } from './api';
import { createIdempotency } from './idempotency';
import { ko as t } from './locales/ko';
import { createRouter } from './router';
import { createSessionController } from './session';
import { PROJECT, SESSION, apiError, json, mockFetch, runView, type Call, type Handler } from './test-utils';

// An override may decline a request by returning undefined; the default backend then answers.
type Override = (call: Call) => ReturnType<Handler> | undefined;

export const ROOTS = { items: [{ id: 'root1', label: '팀 저장소 루트' }] };
export const PROVIDERS = { items: [{ id: 'gh', kind: 'github', host: 'github.com' }] };

// Default backend: an authenticated session with one project. Override per test.
// GET /api/v1/projects/{id} answers, unless a test overrides it, the entry of that ID from the
// list this backend gives (default or archived), so a project a test lists is also the one it
// reads when opened.
export function backend(over: Partial<Record<string, Override>> = {}): Handler {
  // Projects this backend answered to a registration, as the server would read them back.
  const registered = new Map<string, unknown>();
  const handler: Handler = call => {
    const route = `${call.method} ${call.url.split('?')[0]}`;
    if (route === 'POST /api/v1/projects') {
      const pending = answer(call);
      if (pending === 'network') return pending;
      return (async () => {
        const res = await pending;
        if (res.ok) {
          const project = await res.clone().json() as { id?: string };
          if (typeof project.id === 'string') registered.set(project.id, project);
        }
        return res;
      })();
    }
    const one = /^GET \/api\/v1\/projects\/([^/]+)$/.exec(route);
    if (one && !over[route] && !over['*']) {
      return (async () => {
        if (registered.has(one[1]!)) return json(200, registered.get(one[1]!));
        for (const query of ['', '?archived=true']) {
          const listed = await handler({ ...call, url: '/api/v1/projects' + query });
          if (listed === 'network' || !listed.ok) continue;
          const page = await listed.json() as { items: { id: string }[] };
          const found = page.items.find(p => p.id === one[1]);
          if (found) return json(200, found);
        }
        return apiError(404, 'NOT_FOUND');
      })();
    }
    return answer(call);
  };
  const answer: Handler = call => {
    const route = `${call.method} ${call.url.split('?')[0]}`;
    const custom = over[route] ?? over['*'];
    if (custom) {
      const result = custom(call);
      if (result !== undefined) return result;
    }
    switch (route) {
      case 'GET /api/v1/session':
      case 'POST /api/v1/session': return json(200, SESSION);
      case 'DELETE /api/v1/session': return new Response(null, { status: 204 });
      case 'GET /api/v1/source-roots': return json(200, ROOTS);
      case 'GET /api/v1/providers': return json(200, PROVIDERS);
      case 'GET /api/v1/projects': return json(200, { items: [PROJECT], next_cursor: null });
      case 'POST /api/v1/projects': return json(201, { ...PROJECT, id: 'p-new', name: (call.body as { name?: string }).name ?? '' });
      case 'POST /api/v1/projects/p1/runs': return json(202, { id: 'run1', status: 'queued', version: 1, url: '/api/v1/runs/run1' });
      case 'GET /api/v1/runs/run1': return json(200, runView());
      case 'POST /api/v1/runs/run1/cancel': return json(202, { id: 'run1', status: 'cancel_requested', version: 2, url: null });
      case 'GET /api/v1/projects/p1/schedules': return json(200, { items: [], can_manage: false });
      case 'GET /api/v1/project-deletions': return json(200, { items: [] });
      case 'GET /api/v1/account/git-credentials': return json(200, { items: [], personal_fetch_available: true });
    }
    return apiError(404, 'NOT_FOUND');
  };
  return handler;
}

export function renderApp(handler: Handler = backend(), options: { hash?: string; eventSource?: EventSourceFactory } = {}) {
  const m = mockFetch(handler);
  // jsdom has no EventSource: without a fake the app polls, as before the stream existed.
  const api = createApi({ fetch: m.fetch, eventSource: options.eventSource ?? null });
  const replaceState = vi.fn();
  const controller = createSessionController(api, {
    location: { hash: options.hash ?? '', pathname: '/', search: '' },
    history: { state: null, replaceState },
  });
  const idempotency = createIdempotency(null);
  // The app's routes use the real (jsdom) address; the session controller gets its own fake one.
  window.history.replaceState(null, '', '/' + (options.hash ?? ''));
  const router = createRouter(window);
  const view = render(<App api={api} controller={controller} idempotency={idempotency} router={router} />);
  return { ...m, api, controller, idempotency, replaceState, router, ...view };
}

// Let queued promises and zero-delay timers run (works with vitest fake timers).
export const flush = async (times = 6) => {
  for (let i = 0; i < times; i++) await act(async () => {
    await vi.advanceTimersByTimeAsync(0);
    // A newly selected screen can import more modules after rendering.
    await vi.dynamicImportSettled();
  });
};
export const advance = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });

// Back, Forward and followed links change the address before popstate.
// Wait for both React updates and any screen imported by the new route.
export async function goTo(hash: string) {
  window.history.replaceState(null, '', '/' + hash);
  await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
  await flush();
}

export const runCalls = (calls: Call[]) => calls.filter(c => c.method === 'GET' && c.url === '/api/v1/runs/run1');

// Selecting the sample project may need to load the run tab before
// a test can press the start button or read its settings.
export async function openSample() {
  fireEvent.click(screen.getByRole('button', { name: /sample/ }));
  await flush();
}

// The account menu in the header holds the password change, the theme choice and sign-out.
export function openAccountMenu() {
  const toggle = screen.getByRole('button', { name: new RegExp(`^${t.accounts.menu.label}`) });
  if (toggle.getAttribute('aria-expanded') !== 'true') fireEvent.click(toggle);
}

// Starts an analysis of the open project the way a person does: the project's button shows what the
// analysis does, and the button there starts it. button: the first one's name (selected paths
// change it). The panel stays open after a failure, so a retry presses only the second.
export function startRun(button: string = t.runs.start) {
  const panel = () => screen.queryByRole('group', { name: t.runs.start });
  if (panel() === null) fireEvent.click(screen.getByRole('button', { name: button }));
  fireEvent.click(panel()!.querySelector('button.primary')!);
}
