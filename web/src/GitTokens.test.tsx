// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { backend, flush, openAccountMenu, renderApp } from './harness';
import { gitTokensKo as g } from './locales/git-tokens-ko';
import { ko as t } from './locales/ko';
import { PROJECT, apiError, inView, json, rateLimited, type Call } from './test-utils';

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); localStorage.clear(); sessionStorage.clear(); });

// Token-shaped values are put together from parts: the repository is public.
const TOKEN = 'gh' + 'p_' + 'u'.repeat(36);
const NONE = { host: 'github.com', state: 'none', login: null, token_kind: null, last_check: null, saved_at: null, can_save: true, check_available_at: null, personal_fetch_available: true };
const VALID = { ...NONE, state: 'valid', login: 'dana-gh', token_kind: 'classic', last_check: { result: 'valid', checked_at: '2026-12-09T09:00:00Z' },
  saved_at: '2026-12-09T09:00:00Z', check_available_at: '2026-12-09T09:01:00Z' };

async function openAccount(over: Record<string, (c: Call) => Response>) {
  const app = renderApp(backend(over));
  await flush();
  openAccountMenu();
  fireEvent.click(screen.getByRole('button', { name: t.accounts.menu.account }));
  await flush();
  return app;
}
const panel = () => screen.getByRole('region', { name: g.title });
const input = () => within(panel()).getByLabelText(g.tokenInput('github.com')) as HTMLInputElement;

// TC-1015: the account screen's Git access token panel.
describe('personal Git access tokens', () => {
  it('saves a pasted token once, shows state and account, and keeps no value', async () => {
    const { calls } = await openAccount({
      'GET /api/v1/account/git-credentials': () => json(200, { items: [NONE], personal_fetch_available: true }),
      'PUT /api/v1/account/git-credentials': () => json(200, VALID),
    });
    expect(panel().textContent).toContain(g.states.none);
    expect(input().type).toBe('password');
    expect(within(panel()).queryByRole('button', { name: g.removeFor('github.com') })).toBeNull();
    fireEvent.change(input(), { target: { value: ` ${TOKEN} ` } });
    fireEvent.click(within(panel()).getByRole('button', { name: g.save }));
    await flush();
    expect(calls.filter(c => c.url === '/api/v1/account/git-credentials' && c.method === 'PUT').map(c => c.body)).toEqual([{ host: 'github.com', token: TOKEN }]);
    expect(input().value).toBe('');
    expect(panel().textContent).toContain(g.states.valid);
    expect(panel().textContent).toContain(g.login('dana-gh'));
    expect(panel().textContent).toContain(g.saved('github.com'));
    expect(document.body.innerHTML).not.toContain(TOKEN);
  });

  it('says why a token was not saved', async () => {
    await openAccount({
      'GET /api/v1/account/git-credentials': () => json(200, { items: [NONE], personal_fetch_available: true }),
      'PUT /api/v1/account/git-credentials': () => apiError(422, 'GITHUB_TOKEN_REFUSED', 'GitHub refused the token; nothing was saved', false),
    });
    fireEvent.change(input(), { target: { value: TOKEN } });
    fireEvent.click(within(panel()).getByRole('button', { name: g.save }));
    await flush();
    expect(panel().textContent).toContain(g.errors.GITHUB_TOKEN_REFUSED);
    expect(panel().textContent).toContain(g.states.none);
    expect(input().value).toBe('');
    expect(document.body.innerHTML).not.toContain(TOKEN);
  });

  it('checks again, waits when told to, and removes', async () => {
    const answers = [rateLimited(30), json(200, { ...VALID, state: 'rejected', last_check: { result: 'token_refused', checked_at: '2026-12-09T10:00:00Z' } })];
    let n = 0;
    const { calls } = await openAccount({
      'GET /api/v1/account/git-credentials': () => json(200, { items: [VALID], personal_fetch_available: true }),
      'POST /api/v1/account/git-credentials/check': () => answers[n++]!,
      'POST /api/v1/account/git-credentials/remove': () => json(200, NONE),
    });
    const check = () => fireEvent.click(within(panel()).getByRole('button', { name: g.checkFor('github.com') }));
    check();
    await flush();
    expect(panel().textContent).toContain(g.wait(30));
    check();
    await flush();
    expect(panel().textContent).toContain(g.states.rejected);
    fireEvent.click(within(panel()).getByRole('button', { name: g.removeFor('github.com') }));
    await flush();
    expect(calls.find(c => c.url === '/api/v1/account/git-credentials/remove')!.body).toEqual({ host: 'github.com' });
    expect(panel().textContent).toContain(g.states.none);
    expect(panel().textContent).toContain(g.removed('github.com'));
  });
  it('says in one line when analyses read with a personal token would wait', async () => {
    await openAccount({
      'GET /api/v1/account/git-credentials': () => json(200, { items: [NONE], personal_fetch_available: false }),
      'PUT /api/v1/account/git-credentials': () => json(200, { ...VALID, personal_fetch_available: false }),
      'POST /api/v1/account/git-credentials/check': () => json(200, VALID),
    });
    expect(panel().textContent).not.toContain(g.fetchUnavailable);
    fireEvent.change(input(), { target: { value: TOKEN } });
    fireEvent.click(within(panel()).getByRole('button', { name: g.save }));
    await flush();
    expect(panel().textContent).toContain(g.fetchUnavailable);
    fireEvent.click(within(panel()).getByRole('button', { name: g.checkFor('github.com') }));
    await flush();
    expect(panel().textContent).not.toContain(g.fetchUnavailable);
  });
});

// TC-1015: a member sees that the owner's token reads the project, never whose account it is.
describe('a project read with the owner\'s token', () => {
  it('says so on the members panel and in the project details', async () => {
    const project = { ...PROJECT, role: 'runner', can_run: true, can_manage: false, owner_personal_token: true };
    renderApp(backend({ 'GET /api/v1/projects': () => json(200, { items: [project], next_cursor: null }) }), { hash: '#/projects/p1/members' });
    await flush();
    expect(within(screen.getByRole('region', { name: t.accounts.members.title })).getByText(t.projects.ownerPersonalToken)).toBeTruthy();
    expect(screen.getAllByText(t.projects.ownerPersonalToken)).toHaveLength(2);
  });
});

// TC-1079: the account screen. Its one help link opens how to make and use a personal token; that the
// token is stored on the service and not shown again, a refused token and what changing the password
// does to the other sessions stay in view.
describe('account screen markers', () => {
  it('keeps the stored-token line, a refused token and the password effect in view, with one help link', async () => {
    await openAccount({ 'GET /api/v1/account/git-credentials': () => json(200, { items: [{ ...VALID, host: 'git.example.com', state: 'rejected', last_check: { result: 'git_rejected', checked_at: '2026-12-09T10:00:00Z' } }], personal_fetch_available: true }) });
    expect(screen.getAllByRole('link', { name: t.help.label }).map(l => l.getAttribute('href'))).toEqual([t.help.account]);
    expect(inView(within(panel()).getByText(g.hint))).toBe(true);
    expect(inView(within(panel()).getByText(g.states.rejected!, { exact: false }))).toBe(true);
    expect(inView(screen.getByText(t.accounts.password.effect))).toBe(true);
  });
});
