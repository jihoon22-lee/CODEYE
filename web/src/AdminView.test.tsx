// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { backend, flush, renderApp } from './harness';
import { githubCredentialsKo, githubPermissionsKo } from './locales/github-credentials-ko';
import { ko as t } from './locales/ko';
import { agentsKo } from './locales/agents-ko';
import exampleQueue from '../../examples/agent-queue.json';
import { SESSION, apiError, inView, json, rateLimited, type Call } from './test-utils';

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); localStorage.clear(); sessionStorage.clear(); });

const a = t.accounts.admin;
const ADMIN = { ...SESSION, is_admin: true };
const user = (over: Record<string, unknown>) => ({
  id: SESSION.user_id, username: 'dana', display_name: 'Dana', is_admin: true, must_change_password: false, has_password: true,
  disabled: false, disabled_at: null, created_at: '2026-11-01T09:00:00Z', last_login_at: '2026-11-19T08:00:00Z', ...over,
});
const DANA = user({});
const ERIN = user({ id: '6c2a9d14-31f8-4be0-8d57-91a3e0c4f7b2', username: 'erin', display_name: 'Erin', is_admin: false, must_change_password: true, has_password: false, last_login_at: null });
const LINK = 'https://codeye.example/#launch=ONE-TIME-LINK-SECRET-0000000000000000000';
const ROOT = { id: 'r0000000-0000-4000-8000-000000000001', label: 'team-root', created_at: '2026-11-01T00:00:00Z', grants: [{ user_id: SESSION.user_id, username: 'dana', granted_at: '2026-11-02T00:00:00Z' }] };

const SETTINGS = { others_model_review: true, others_build_scripts: false, schedule_skip_unchanged: true, schedule_skip_max_age_hours: 168,
  updated_at: '2026-11-20T00:00:00Z', service_origin: 'http://codeye.lan:7331',
  service_addresses: [{ origin: 'http://127.0.0.1:7331', kind: 'this_machine' }, { origin: 'http://main:7331', kind: 'name' },
    { origin: 'http://codeye.lan:7331', kind: 'lan' }, { origin: 'http://100.108.34.23:7331', kind: 'vpn' }] };
const CREDENTIAL = { host: 'github.com', kind: 'github', state: 'stored_unchecked', reason: 'no_token_last_start', token_file: 'token_file_mode',
  source: 'file /home/svc/.config/codeye/github-token', config_source: null, account: 'octo', can_check: true, can_save: false, can_remove: false, check_available_at: null,
  last_check: { result: 'valid', checked_at: '2026-12-01T09:00:00Z', checked_by: 'start', checked_by_user_id: null, checked_by_username: null } };
const CREDENTIALS = { managed: true, check_interval_seconds: 60, items: [CREDENTIAL,
  { host: 'git.example.test', kind: null, state: 'missing', reason: 'not_stored_yet', token_file: null, source: 'env CODEYE_GHES_TOKEN', config_source: null, account: null, can_check: false, can_save: false, can_remove: false, check_available_at: null, last_check: null }] };
const RETENTION = {
  mode: 'report', every_seconds: 86400, older_than_seconds: 2592000,
  controller: { scope: 'controller', node_id: null, node_name: null, mode: 'report', older_than_seconds: 2592000, started_at: '2026-11-30T03:00:00Z',
    finished_at: '2026-11-30T03:00:02Z', outcome: 'succeeded', reason: null, candidates: 1840, candidate_bytes: 734003200, removed: 0, removed_bytes: 0,
    failed: 0, more: false, detail: {} },
  nodes: [{ scope: 'node', node_id: 'n1', node_name: 'build-1', mode: 'apply', older_than_seconds: 2592000, started_at: '2026-11-30T03:10:00Z',
    finished_at: '2026-11-30T03:10:09Z', outcome: 'partial', reason: 'controller_unreachable', candidates: 11, candidate_bytes: 2684354560, removed: 11,
    removed_bytes: 2684354560, failed: 0, more: true, detail: { workspace: 9, snapshots_kept_unconfirmed: 3, workspace_kept_unknown: 2, retired_agent_kept_awaiting_operator: 1 } }],
  files_queued: 2, files_failed: 1, deletions_running: 1, deletions_failed: 0,
};
type Over = Record<string, (c: Call) => Response | Promise<Response> | undefined>;
async function openAdmin(over: Over = {}) {
  const app = renderApp(backend({
    'GET /api/v1/session': () => json(200, ADMIN),
    'GET /api/v1/admin/users': c => json(200, c.url.includes('cursor=')
      ? { items: [ERIN], next_cursor: null }
      : { items: [DANA], next_cursor: SESSION.user_id }),
    'GET /api/v1/admin/source-roots': () => json(200, { items: [ROOT] }),
    'GET /api/v1/admin/providers': () => json(200, { items: [{ id: 'gh', kind: 'github', host: 'github.com', api_url: null }] }),
    'GET /api/v1/audit': () => json(200, { items: [], next_cursor: null }),
    'GET /api/v1/admin/settings': () => json(200, SETTINGS),
    'GET /api/v1/admin/github-credentials': () => json(200, CREDENTIALS),
    'GET /api/v1/admin/retention': () => json(200, RETENTION),
    ...over,
  }));
  await flush();
  fireEvent.click(screen.getByRole('button', { name: t.accounts.nav.admin }));
  await flush();
  return app;
}
const adminTab = (name: string) => fireEvent.click(within(screen.getByRole('navigation', { name: a.tabs.label })).getByRole('button', { name }));
const userRow = (name: RegExp) => within(screen.getByRole('table', { name: a.usersCaption })).getAllByRole('row').find(r => name.test(r.textContent ?? ''))!;

describe('admin navigation', () => {
  it('has no admin area for a non-admin', async () => {
    const { calls } = renderApp();
    await flush();
    expect(screen.queryByRole('button', { name: t.accounts.nav.admin })).toBeNull();
    expect(calls.some(c => c.url.startsWith('/api/v1/admin') || c.url.startsWith('/api/v1/audit'))).toBe(false);
  });

  it('opens the admin area for an admin and says it grants no project access', async () => {
    await openAdmin();
    expect(screen.getByRole('heading', { name: a.title, level: 1 })).toBeTruthy();
    expect(screen.getByText(a.noProjectAccess)).toBeTruthy();
    // The tabs come right after the title and its one-line notice.
    const nav = screen.getByRole('navigation', { name: a.tabs.label });
    expect(nav.previousElementSibling?.querySelector('h1')).toBeTruthy();
  });

  it('drops the admin area when the server says the role is gone', async () => {
    let admin = true;
    await openAdmin({
      'GET /api/v1/session': () => json(200, admin ? ADMIN : SESSION),
      'GET /api/v1/admin/providers': () => { admin = false; return apiError(403, 'FORBIDDEN'); },
    });
    adminTab(a.tabs.providers);
    await flush();
    expect(screen.queryByRole('button', { name: t.accounts.nav.admin })).toBeNull();
    expect(screen.getByRole('heading', { name: t.projects.title })).toBeTruthy();
  });
});

describe('admin users', () => {
  it('lists every page of users with their state', async () => {
    const { calls } = await openAdmin();
    expect(calls.filter(c => c.url.startsWith('/api/v1/admin/users')).map(c => c.url))
      .toEqual(['/api/v1/admin/users?limit=200', `/api/v1/admin/users?limit=200&cursor=${SESSION.user_id}`]);
    expect(userRow(/Dana/).textContent).toContain(a.badgeAdmin);
    expect(userRow(/Dana/).textContent).toContain(a.you);
    expect(userRow(/Erin/).textContent).toContain(a.badgeMustChange);
    expect(userRow(/Erin/).textContent).toContain(a.neverLoggedIn);
    // No reset for oneself: the server refuses it.
    expect(within(userRow(/Dana/)).queryByRole('button', { name: a.rowAction('Dana (dana)', a.reset) })).toBeNull();
    // Each row's buttons say whose row they act on.
    expect(within(userRow(/Erin/)).getByRole('button', { name: a.rowAction('Erin (erin)', a.reset) }).textContent).toBe(a.reset);
    expect(within(userRow(/Dana/)).getByRole('button', { name: a.rowAction('Dana (dana)', a.disable) })).toBeTruthy();
    // The rows stay a table for assistive technology when a narrow screen stacks them.
    const table = screen.getByRole('table', { name: a.usersCaption });
    expect(within(table).getAllByRole('columnheader').map(h => h.textContent)).toEqual([...a.userColumns]);
    expect(within(userRow(/Erin/)).getAllByRole('cell').map(c => c.getAttribute('data-label'))).toEqual([...a.userColumns]);
  });

  it('shows a created user\'s login link once, with a copy button, and never again after closing', async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const { calls, container } = await openAdmin({
      'POST /api/v1/admin/users': () => json(201, { user: user({ id: 'f0000000-0000-4000-8000-000000000002', username: 'finn', display_name: null, is_admin: false, must_change_password: true, has_password: false }), login_link: { url: LINK, expires_at: '2026-11-19T09:10:00Z' } }),
    });
    fireEvent.change(screen.getByLabelText(a.createUsername), { target: { value: 'Finn' } });
    fireEvent.click(screen.getByRole('button', { name: a.createSubmit }));
    await flush();
    expect(calls.find(c => c.method === 'POST' && c.url === '/api/v1/admin/users')!.body).toEqual({ username: 'finn' });
    const box = screen.getByRole('region', { name: a.linkTitle('finn') });
    expect((within(box).getByLabelText(a.linkLabel) as HTMLInputElement).value).toBe(LINK);
    expect(within(box).getByText(a.linkOnce)).toBeTruthy();
    // Not a link: opening it here would sign this browser in as the new user.
    expect(container.querySelector(`a[href*="launch"]`)).toBeNull();
    fireEvent.click(within(box).getByRole('button', { name: a.copy }));
    await flush();
    expect(writeText).toHaveBeenCalledWith(LINK);
    expect(within(box).getByRole('status').textContent).toBe(a.copied);
    fireEvent.click(within(box).getByRole('button', { name: a.linkClose }));
    await flush();
    expect(screen.queryByRole('region', { name: a.linkTitle('finn') })).toBeNull();
    // Gone from the page and never stored; switching tabs does not bring it back.
    adminTab(a.tabs.providers);
    adminTab(a.tabs.users);
    await flush();
    expect([container.innerHTML, JSON.stringify({ ...localStorage }), JSON.stringify({ ...sessionStorage }), location.href].join('\n')).not.toContain('ONE-TIME-LINK-SECRET');
  });

  it('says when a username is taken', async () => {
    await openAdmin({ 'POST /api/v1/admin/users': () => apiError(409, 'CONFLICT') });
    fireEvent.change(screen.getByLabelText(a.createUsername), { target: { value: 'erin' } });
    fireEvent.click(screen.getByRole('button', { name: a.createSubmit }));
    await flush();
    expect(screen.getByRole('alert').textContent).toContain(a.createTaken);
  });

  it('disables a user only after confirmation', async () => {
    const { calls } = await openAdmin({ 'POST /api/v1/admin/users/6c2a9d14-31f8-4be0-8d57-91a3e0c4f7b2/disable': () => json(200, { ...ERIN, disabled: true }) });
    fireEvent.click(within(userRow(/Erin/)).getByRole('button', { name: a.rowAction('Erin (erin)', a.disable) }));
    expect(calls.some(c => c.url.endsWith('/disable'))).toBe(false);
    expect(within(userRow(/Erin/)).getByText(a.disableConfirm('Erin (erin)'))).toBeTruthy();
    fireEvent.click(within(userRow(/Erin/)).getByRole('button', { name: a.disableYes }));
    await flush();
    expect(calls.filter(c => c.method === 'POST' && c.url.endsWith('/disable'))).toHaveLength(1);
  });

  // TC-482
  it('enables a disabled user only after a confirmation that says what comes back, resetting the password by default', async () => {
    let disabled = true;
    const enabled = { ...ERIN, is_admin: true, disabled: false, has_password: false, must_change_password: true };
    const { calls } = await openAdmin({
      'GET /api/v1/admin/users': () => json(200, { items: [DANA, disabled ? { ...ERIN, is_admin: true, disabled } : enabled], next_cursor: null }),
      'POST /api/v1/admin/users/6c2a9d14-31f8-4be0-8d57-91a3e0c4f7b2/enable': () => { disabled = false; return json(200, { user: enabled, login_link: { url: LINK, expires_at: '2026-11-19T09:10:00Z' } }); },
    });
    const row = () => userRow(/Erin/);
    expect(row().textContent).toContain(a.badgeDisabled);
    // A disabled row offers only the enable action.
    expect(within(row()).queryByRole('button', { name: a.rowAction('Erin (erin)', a.disable) })).toBeNull();
    fireEvent.click(within(row()).getByRole('button', { name: a.rowAction('Erin (erin)', a.enable) }));
    expect(calls.some(c => c.url.endsWith('/enable'))).toBe(false);
    expect(within(row()).getByText(a.enableConfirm('Erin (erin)', true))).toBeTruthy();
    // The reset is on by default and its help says what leaving it off means.
    const reset = within(row()).getByRole('checkbox', { name: a.enableReset }) as HTMLInputElement;
    expect(reset.checked).toBe(true);
    expect(within(row()).getByText(a.enableResetHelp)).toBeTruthy();
    fireEvent.click(within(row()).getByRole('button', { name: a.enableYes }));
    await flush();
    const sent = calls.filter(c => c.method === 'POST' && c.url.endsWith('/enable'));
    expect(sent).toHaveLength(1);
    expect(sent[0].body).toEqual({ reset_password: true });
    expect(row().textContent).toContain(a.badgeActive);
    // The reset's one-time link is shown as a created user's is.
    const box = screen.getByRole('region', { name: a.linkTitle('Erin (erin)') });
    expect((within(box).getByLabelText(a.linkLabel) as HTMLInputElement).value).toBe(LINK);
  });

  it('enables without a reset when the choice is turned off, and keeps the earlier password', async () => {
    const { calls } = await openAdmin({
      'GET /api/v1/admin/users': () => json(200, { items: [DANA, { ...ERIN, disabled: true }], next_cursor: null }),
      'POST /api/v1/admin/users/6c2a9d14-31f8-4be0-8d57-91a3e0c4f7b2/enable': () => json(200, { user: { ...ERIN, disabled: false }, login_link: null }),
    });
    fireEvent.click(within(userRow(/Erin/)).getByRole('button', { name: a.rowAction('Erin (erin)', a.enable) }));
    fireEvent.click(within(userRow(/Erin/)).getByRole('checkbox', { name: a.enableReset }));
    fireEvent.click(within(userRow(/Erin/)).getByRole('button', { name: a.enableYes }));
    await flush();
    expect(calls.find(c => c.method === 'POST' && c.url.endsWith('/enable'))!.body).toEqual({ reset_password: false });
    expect(screen.queryByRole('region', { name: a.linkTitle('Erin (erin)') })).toBeNull();
  });

  it('says a login-link-only user has no password to reset and enables it without one', async () => {
    const linkOnly = user({ id: 'f0000000-0000-4000-8000-000000000009', username: null, display_name: 'Link only', is_admin: false, has_password: false, disabled: true, disabled_at: '2026-11-18T09:00:00Z' });
    const { calls } = await openAdmin({
      'GET /api/v1/admin/users': () => json(200, { items: [DANA, linkOnly], next_cursor: null }),
      'POST /api/v1/admin/users/f0000000-0000-4000-8000-000000000009/enable': () => json(200, { user: { ...linkOnly, disabled: false, disabled_at: null }, login_link: null }),
    });
    fireEvent.click(within(userRow(/Link only/)).getByRole('button', { name: a.rowAction('Link only', a.enable) }));
    expect(within(userRow(/Link only/)).queryByRole('checkbox')).toBeNull();
    expect(within(userRow(/Link only/)).getByText(a.enableResetNotApplicable)).toBeTruthy();
    fireEvent.click(within(userRow(/Link only/)).getByRole('button', { name: a.enableYes }));
    await flush();
    expect(calls.find(c => c.method === 'POST' && c.url.endsWith('/enable'))!.body).toEqual({ reset_password: false });
  });

  it('re-reads the user list when the tab is opened again, keeping the shown rows and starting one read at a time', async () => {
    let signedUp = false;
    const FINN = user({ id: 'f0000000-0000-4000-8000-000000000003', username: null, email: 'finn@example.test', display_name: null, is_admin: false });
    const { calls } = await openAdmin({
      'GET /api/v1/admin/users': () => json(200, { items: signedUp ? [DANA, ERIN, FINN] : [DANA, ERIN], next_cursor: null }),
    });
    const reads = () => calls.filter(c => c.method === 'GET' && c.url.startsWith('/api/v1/admin/users')).length;
    expect(reads()).toBe(1);
    expect(screen.getByRole('table', { name: a.usersCaption }).textContent).not.toContain('finn@example.test');
    // Someone signs up while the admin screen stays open.
    signedUp = true;
    adminTab(a.tabs.providers);
    await flush();
    adminTab(a.tabs.users);
    await flush();
    expect(reads()).toBe(2);
    expect(userRow(/finn@example\.test/)).toBeTruthy();
    // Opening the tab that is already open reads nothing.
    adminTab(a.tabs.users);
    await flush();
    expect(reads()).toBe(2);
  });

  it('does not start a second read while one is in flight, and keeps the rows visible and busy meanwhile', async () => {
    let first = true;
    let unblock: () => void = () => {};
    const gate = new Promise<void>(resolve => { unblock = resolve; });
    const FINN = user({ id: 'f0000000-0000-4000-8000-000000000003', username: null, email: 'finn@example.test', display_name: null, is_admin: false });
    const { calls } = await openAdmin({
      'GET /api/v1/admin/users': () => {
        if (first) { first = false; return json(200, { items: [DANA, ERIN], next_cursor: null }); }
        return gate.then(() => json(200, { items: [DANA, ERIN, FINN], next_cursor: null }));
      },
    });
    const reads = () => calls.filter(c => c.method === 'GET' && c.url.startsWith('/api/v1/admin/users')).length;
    const box = () => screen.getByRole('table', { name: a.usersCaption }).parentElement!;
    adminTab(a.tabs.providers);
    adminTab(a.tabs.users);
    await flush();
    expect(reads()).toBe(2);
    // The shown rows stay, marked busy, with no empty state or skeleton in between.
    expect(box().getAttribute('aria-busy')).toBe('true');
    expect(userRow(/Erin/)).toBeTruthy();
    expect(screen.queryByText(a.usersEmpty)).toBeNull();
    // Opening the tab again while that read runs starts no other.
    adminTab(a.tabs.providers);
    adminTab(a.tabs.users);
    await flush();
    expect(reads()).toBe(2);
    unblock();
    await flush();
    expect(box().getAttribute('aria-busy')).toBe('false');
    expect(userRow(/finn@example\.test/)).toBeTruthy();
  });

  it('re-reads the service switches when the service tab is opened again', async () => {
    let changed = false;
    const { calls } = await openAdmin({
      'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, others_build_scripts: changed }),
    });
    const reads = () => calls.filter(c => c.method === 'GET' && c.url === '/api/v1/admin/settings').length;
    adminTab(a.tabs.service);
    await flush();
    const before = reads();
    expect((document.getElementById('switch-others-build-scripts') as HTMLInputElement).checked).toBe(false);
    // Another administrator turns the switch on meanwhile.
    changed = true;
    adminTab(a.tabs.users);
    adminTab(a.tabs.service);
    await flush();
    expect(reads()).toBe(before + 1);
    expect((document.getElementById('switch-others-build-scripts') as HTMLInputElement).checked).toBe(true);
  });

  it('lists providers read-only', async () => {
    await openAdmin();
    adminTab(a.tabs.providers);
    await flush();
    const table = screen.getByRole('table', { name: a.providersCaption });
    expect(table.textContent).toContain('github.com');
    expect(within(table).queryByRole('button')).toBeNull();
  });
});

// TC-481
describe('platform GitHub credentials', () => {
  const g = githubCredentialsKo;
  const row = (host: string) => within(screen.getByRole('table', { name: g.caption })).getAllByRole('row').find(r => r.textContent?.includes(host))!;

  it('shows each host\'s state, reason, token file problem and last check from the codes', async () => {
    await openAdmin();
    adminTab(a.tabs.providers);
    await flush();
    const gh = row('github.com');
    expect(gh.textContent).toContain(g.states.stored_unchecked);
    expect(gh.textContent).toContain(g.reasons.no_token_last_start);
    expect(gh.textContent).toContain(g.tokenFile(g.reasons.token_file_mode!));
    expect(gh.textContent).toContain(`${g.results.valid} (${g.account('octo')})`);
    expect(gh.textContent).toContain(g.checkedBy.start);
    const ghes = row('git.example.test');
    expect(ghes.textContent).toContain(g.states.missing);
    expect(ghes.textContent).toContain(g.reasons.not_stored_yet);
    expect(ghes.textContent).toContain(g.never);
    expect(ghes.textContent).toContain(g.notApproved);
    expect(within(ghes).queryByRole('button')).toBeNull();
  });

  it('re-checks a host, shows the new result, and says when to wait', async () => {
    const answers = [
      json(200, { ...CREDENTIAL, state: 'configured', reason: null, token_file: 'ok', account: null,
        last_check: { result: 'token_refused', checked_at: '2026-12-03T10:00:00Z', checked_by: 'administrator', checked_by_user_id: SESSION.user_id, checked_by_username: 'dana' } }),
      rateLimited(42),
    ];
    let n = 0;
    const { calls } = await openAdmin({ 'POST /api/v1/admin/github-credentials/check': () => answers[n++]! });
    adminTab(a.tabs.providers);
    await flush();
    fireEvent.click(within(row('github.com')).getByRole('button', { name: g.checkFor('github.com') }));
    await flush();
    expect(calls.find(c => c.url === '/api/v1/admin/github-credentials/check')!.body).toEqual({ host: 'github.com' });
    expect(row('github.com').textContent).toContain(g.results.token_refused);
    expect(row('github.com').textContent).toContain(g.checkedBy.administrator('dana'));
    expect(row('github.com').textContent).toContain(g.states.configured);
    fireEvent.click(within(row('github.com')).getByRole('button', { name: g.checkFor('github.com') }));
    await flush();
    expect(row('github.com').textContent).toContain(g.checkWait(42));
  });

  // TC-1062
  describe('saving a token', () => {
    const TOKEN = 'gh' + 'p_' + 'a'.repeat(36);
    const ITEM = { ...CREDENTIAL, host: 'github.com', source: 'env CODEYE_PLATFORM_GITHUB_TOKEN', can_save: true, state: 'missing', reason: 'not_stored_yet', can_check: false, account: null, last_check: null };
    const SAVED = { ...CREDENTIAL, token_file: null, source: 'administrator', config_source: 'env CODEYE_PLATFORM_GITHUB_TOKEN', state: 'configured', reason: null, can_save: true, can_remove: true,
      account: 'octo', last_check: { result: 'valid', checked_at: '2026-12-09T10:00:00Z', checked_by: 'administrator', checked_by_user_id: SESSION.user_id, checked_by_username: 'dana' } };
    const input = (host: string) => within(row(host)).getByLabelText(g.tokenInput(host)) as HTMLInputElement;
    const list = { 'GET /api/v1/admin/github-credentials': () => json(200, { managed: true, check_interval_seconds: 60, items: [ITEM] }) };

    it('sends the pasted token once, shows the account and source, and clears the field', async () => {
      const { calls } = await openAdmin({ ...list, 'PUT /api/v1/admin/github-credentials/token': () => json(200, SAVED) });
      adminTab(a.tabs.providers);
      await flush();
      expect(input('github.com').type).toBe('password');
      expect(row('github.com').textContent).toContain(g.configWins('env CODEYE_PLATFORM_GITHUB_TOKEN'));
      fireEvent.change(input('github.com'), { target: { value: TOKEN } });
      fireEvent.click(within(row('github.com')).getByRole('button', { name: g.save }));
      await flush();
      expect(calls.find(c => c.url === '/api/v1/admin/github-credentials/token')!.body).toEqual({ host: 'github.com', token: TOKEN });
      expect(input('github.com').value).toBe('');
      expect(row('github.com').textContent).toContain(g.saved('github.com', 'octo'));
      expect(row('github.com').textContent).toContain(g.source('administrator'));
      expect(document.body.innerHTML).not.toContain(TOKEN);
      expect(within(row('github.com')).getByRole('button', { name: g.removeFor('github.com') })).toBeTruthy();
    });

    it('says GitHub refused the token and keeps nothing in the field', async () => {
      const { calls } = await openAdmin({ ...list, 'PUT /api/v1/admin/github-credentials/token': () => apiError(422, 'GITHUB_TOKEN_REFUSED', 'GitHub refused the token; nothing was saved', false) });
      adminTab(a.tabs.providers);
      await flush();
      fireEvent.change(input('github.com'), { target: { value: TOKEN } });
      fireEvent.click(within(row('github.com')).getByRole('button', { name: g.save }));
      await flush();
      expect(calls.filter(c => c.url === '/api/v1/admin/github-credentials/token')).toHaveLength(1);
      expect(row('github.com').textContent).toContain(g.saveErrors.GITHUB_TOKEN_REFUSED);
      expect(input('github.com').value).toBe('');
      expect(document.body.innerHTML).not.toContain(TOKEN);
    });

    it('removes an administrator-saved token', async () => {
      const { calls } = await openAdmin({ 'GET /api/v1/admin/github-credentials': () => json(200, { managed: true, check_interval_seconds: 60, items: [SAVED] }),
        'POST /api/v1/admin/github-credentials/token/remove': () => json(200, ITEM) });
      adminTab(a.tabs.providers);
      await flush();
      fireEvent.click(within(row('github.com')).getByRole('button', { name: g.removeFor('github.com') }));
      await flush();
      expect(calls.find(c => c.url === '/api/v1/admin/github-credentials/token/remove')!.body).toEqual({ host: 'github.com' });
      expect(row('github.com').textContent).toContain(g.removed('github.com'));
      expect(within(row('github.com')).queryByRole('button', { name: g.removeFor('github.com') })).toBeNull();
    });
  });

  it('says so when the controller does not manage the installation', async () => {
    await openAdmin({ 'GET /api/v1/admin/github-credentials': () => json(200, { managed: false, check_interval_seconds: 60, items: [] }) });
    adminTab(a.tabs.providers);
    await flush();
    expect(screen.getByText(g.unmanaged)).toBeTruthy();
  });
});

describe('GitHub permission check', () => {
  const p = githubPermissionsKo;
  const cap = (name: string, state: string, reason: string) => ({ name, state, reason });
  const CHECK = {
    host: 'github.com', repository: 'acme/widget', checked_at: '2026-12-03T09:00:00Z', token_kind: 'other', scopes: null, account: 'octo', installation: null,
    capabilities: [cap('read_repository', 'granted', 'read_request_succeeded'), cap('read_contents', 'granted', 'read_request_succeeded'),
      cap('read_pull_requests', 'missing', 'github_forbidden'), cap('write_pull_request_comments', 'unknown', 'token_permissions_not_exposed'),
      cap('write_issues', 'unknown', 'token_permissions_not_exposed'), cap('read_collaborator_permission', 'not_checked', 'github_rate_limited')],
  };
  const capRow = (name: string) => document.querySelector<HTMLTableRowElement>(`tr[data-capability="${name}"]`)!;
  const form = () => screen.getByRole('region', { name: p.title });

  it('checks a repository and shows each capability, what is lost and where it is granted; unknown is never possible', async () => {
    const { calls } = await openAdmin({ 'GET /api/v1/admin/github-credentials/permissions': () => json(200, CHECK) });
    adminTab(a.tabs.providers);
    await flush();
    // Only approved hosts are offered (git.example.test is not approved here).
    const select = within(form()).getByLabelText(p.host) as HTMLSelectElement;
    expect([...select.options].map(o => o.value)).toEqual(['github.com']);
    fireEvent.change(within(form()).getByLabelText(p.repository), { target: { value: 'acme/widget' } });
    fireEvent.click(within(form()).getByRole('button', { name: p.submit }));
    await flush();
    expect(calls.find(c => c.url.startsWith('/api/v1/admin/github-credentials/permissions'))!.url)
      .toBe('/api/v1/admin/github-credentials/permissions?host=github.com&repository=acme%2Fwidget');
    expect(screen.getByRole('table', { name: p.caption('github.com/acme/widget') })).toBeTruthy();
    expect(capRow('read_repository').textContent).toContain(p.states.granted);
    expect(capRow('read_repository').textContent).not.toContain(p.capabilities.read_repository!.lose);
    const pulls = capRow('read_pull_requests').textContent!;
    expect(pulls).toContain(p.states.missing);
    expect(pulls).toContain(p.reasons.github_forbidden);
    expect(pulls).toContain(p.capabilities.read_pull_requests!.lose);
    expect(pulls).toContain(p.grantHere(p.capabilities.read_pull_requests!.grant));
    const issues = capRow('write_issues').textContent!;
    expect(issues).toContain(p.states.unknown);
    expect(issues).not.toContain(p.states.granted);
    expect(issues).toContain(p.notGranted);
    expect(issues).toContain(p.ifMissing(p.capabilities.write_issues!.lose));
    const collab = capRow('read_collaborator_permission').textContent!;
    expect(collab).toContain(p.states.not_checked);
    expect(collab).toContain(p.reasons.github_rate_limited);
    expect(collab).not.toContain(p.capabilities.read_collaborator_permission!.lose);
    expect(form().textContent).toContain(p.tokenKind(p.tokenKinds.other!));
    // The state's colour repeats its word, as the run statuses do.
    const tone = (name: string) => capRow(name).querySelector('.badge')!.className;
    expect(tone('read_repository')).toBe('badge tone-ok');
    expect(tone('read_pull_requests')).toBe('badge tone-bad');
    expect(tone('write_issues')).toBe('badge tone-warn');
    expect(tone('read_collaborator_permission')).toBe('badge tone-neutral');
  });

  it('shows a classic token\'s scopes and an installation\'s coverage', async () => {
    const answers = [
      { ...CHECK, repository: null, token_kind: 'classic', scopes: ['read:org', 'workflow'],
        capabilities: CHECK.capabilities.map(c => c.name.startsWith('write_') ? cap(c.name, 'missing', 'classic_scope_missing') : cap(c.name, 'not_checked', 'repository_not_given')) },
      { ...CHECK, token_kind: 'app_installation', account: null, installation: { repository_selection: 'selected', total_count: 2, includes_repository: false },
        capabilities: CHECK.capabilities.map(c => c.name.startsWith('write_') ? cap(c.name, 'missing', 'installation_excludes_repository') : cap(c.name, 'granted', 'read_request_succeeded')) },
    ];
    let n = 0;
    await openAdmin({ 'GET /api/v1/admin/github-credentials/permissions': () => json(200, answers[n++]) });
    adminTab(a.tabs.providers);
    await flush();
    fireEvent.click(within(form()).getByRole('button', { name: p.submit }));
    await flush();
    expect(form().textContent).toContain(p.scopes('read:org, workflow'));
    expect(screen.getByRole('table', { name: p.caption(`github.com ${p.tokenOnly}`) })).toBeTruthy();
    expect(capRow('write_issues').textContent).toContain(p.reasons.classic_scope_missing);
    fireEvent.change(within(form()).getByLabelText(p.repository), { target: { value: 'acme/widget' } });
    fireEvent.click(within(form()).getByRole('button', { name: p.submit }));
    await flush();
    expect(form().textContent).toContain(p.installation.selected(2));
    expect(form().textContent).toContain(p.installation.excludes);
    expect(capRow('write_issues').textContent).toContain(p.reasons.installation_excludes_repository);
  });

  it('refuses a malformed repository without asking and shows a failed check', async () => {
    const { calls } = await openAdmin({ 'GET /api/v1/admin/github-credentials/permissions': () => apiError(404, 'NOT_FOUND', 'this host is not an approved Git provider', false) });
    adminTab(a.tabs.providers);
    await flush();
    fireEvent.change(within(form()).getByLabelText(p.repository), { target: { value: 'not a repository' } });
    fireEvent.click(within(form()).getByRole('button', { name: p.submit }));
    await flush();
    expect(within(form()).getByRole('alert').textContent).toBe(p.repositoryInvalid);
    expect(calls.some(c => c.url.startsWith('/api/v1/admin/github-credentials/permissions'))).toBe(false);
    fireEvent.change(within(form()).getByLabelText(p.repository), { target: { value: 'acme/widget' } });
    fireEvent.click(within(form()).getByRole('button', { name: p.submit }));
    await flush();
    expect(form().textContent).toContain(p.failed);
    expect(document.querySelector('tr[data-capability]')).toBeNull();
  });
});

describe('shared service', () => {
  it('shows node reservations and saves only the edited agent limits', async () => {
    const { calls } = await openAdmin({
      'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, agent_queue: exampleQueue }),
      'PUT /api/v1/admin/settings': c => json(200, { ...SETTINGS, agent_queue: { ...exampleQueue, ...(c.body as object) } }),
    });
    adminTab(a.tabs.service);
    await flush();
    const section = screen.getByRole('region', { name: agentsKo.queue });
    expect(section.textContent).toContain(agentsKo.seats(4, 2));
    expect(section.textContent).toContain(agentsKo.waits.model_capacity);
    expect(section.textContent).toContain(exampleQueue.nodes[0]!.name);
    const field = within(section).getByRole('spinbutton', { name: agentsKo.limit }) as HTMLInputElement;
    const save = within(section).getByRole('button', { name: agentsKo.save }) as HTMLButtonElement;
    fireEvent.change(field, { target: { value: '10001' } });
    expect(save.disabled).toBe(true);
    fireEvent.change(field, { target: { value: '1' } });
    fireEvent.click(screen.getByText(agentsKo.refresh));
    await flush();
    expect(field.value).toBe('1');
    fireEvent.click(save);
    await flush();
    expect(calls.filter(c => c.method === 'PUT').map(c => c.body)).toEqual([{ max_active_agents: 1 }]);
    expect(section.textContent).toContain(agentsKo.draining);
  });

  it('shows the address to share and changes the two switches', async () => {
    const { calls } = await openAdmin({ 'PUT /api/v1/admin/settings': c => json(200, { ...SETTINGS, ...(c.body as object) }) });
    // The addresses belong to the service tab; the users tab opens first and does not show them.
    expect(document.getElementById('service-address')).toBeNull();
    adminTab(a.tabs.service);
    await flush();
    expect(document.getElementById('service-address')!.textContent).toContain(a.serviceAddress);
    expect(document.getElementById('service-address-value')!.textContent).toBe('http://codeye.lan:7331');
    const review = document.getElementById('switch-others-model-review') as HTMLInputElement;
    const scripts = document.getElementById('switch-others-build-scripts') as HTMLInputElement;
    expect(screen.getByLabelText(a.othersModelReview)).toBe(review);
    expect(screen.getByLabelText(a.othersBuildScripts)).toBe(scripts);
    expect(review.checked).toBe(true);
    expect(scripts.checked).toBe(false);
    fireEvent.click(scripts);
    await flush();
    expect(calls.find(c => c.method === 'PUT' && c.url === '/api/v1/admin/settings')!.body).toEqual({ others_build_scripts: true });
    expect((document.getElementById('switch-others-build-scripts') as HTMLInputElement).checked).toBe(true);
    expect(screen.getAllByRole('status').some(x => x.textContent === a.changed)).toBe(true);
  });

  it('changes skipping unchanged scheduled runs and the basis report\'s maximum age', async () => {
    const { calls } = await openAdmin({ 'PUT /api/v1/admin/settings': c => json(200, { ...SETTINGS, ...(c.body as object) }) });
    adminTab(a.tabs.service);
    await flush();
    const skip = screen.getByLabelText(a.scheduleSkipUnchanged) as HTMLInputElement;
    expect(skip.checked).toBe(true);
    fireEvent.click(skip);
    await flush();
    const puts = () => calls.filter(c => c.method === 'PUT' && c.url === '/api/v1/admin/settings').map(c => c.body);
    expect(puts()).toEqual([{ schedule_skip_unchanged: false }]);
    expect((screen.getByLabelText(a.scheduleSkipUnchanged) as HTMLInputElement).checked).toBe(false);
    const age = screen.getByLabelText(a.scheduleSkipMaxAge) as HTMLInputElement;
    expect(age.value).toBe('168');
    for (const bad of ['0', '8761', '1.5', 'week']) {
      fireEvent.change(age, { target: { value: bad } });
      fireEvent.click(screen.getByRole('button', { name: a.scheduleSkipMaxAgeSave }));
      await flush();
      expect(screen.getByRole('alert').textContent).toBe(a.scheduleSkipMaxAgeInvalid);
    }
    expect(puts()).toHaveLength(1);
    fireEvent.change(age, { target: { value: '24' } });
    fireEvent.click(screen.getByRole('button', { name: a.scheduleSkipMaxAgeSave }));
    await flush();
    expect(puts()[1]).toEqual({ schedule_skip_max_age_hours: 24 });
    expect((screen.getByLabelText(a.scheduleSkipMaxAge) as HTMLInputElement).value).toBe('24');
    expect(screen.queryByText(a.scheduleSkipMaxAgeInvalid)).toBeNull();
  });

  it('shows no skip settings to a server that predates them', async () => {
    const { schedule_skip_unchanged: _, schedule_skip_max_age_hours: __, ...older } = SETTINGS;
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, older) });
    adminTab(a.tabs.service);
    await flush();
    expect(screen.queryByLabelText(a.scheduleSkipUnchanged)).toBeNull();
    expect(screen.queryByLabelText(a.scheduleSkipMaxAge)).toBeNull();
  });

  it('lists every address the service answers on, grouped by network', async () => {
    await openAdmin({});
    adminTab(a.tabs.service);
    await flush();
    const box = document.getElementById('service-addresses')!;
    expect(box.textContent).toContain(a.serviceAddresses);
    const groups = [...box.querySelectorAll('dt')].map(x => x.textContent);
    expect(groups).toEqual([a.addressKinds.lan, a.addressKinds.vpn, a.addressKinds.name, a.addressKinds.this_machine]);
    expect(box.textContent).toContain('http://100.108.34.23:7331');
    expect(box.textContent).toContain(a.serviceAddressesHelp);
  });

  it('says a loopback-only service has no address to share', async () => {
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, service_origin: null }) });
    adminTab(a.tabs.service);
    await flush();
    expect(document.getElementById('service-address')!.textContent).toContain(a.serviceAddressLocal);
    expect(document.getElementById('service-addresses')).toBeNull();
  });

  // TC-1122: the service tab shows the certificate's end date, warns within 30 days and more strongly once expired.
  it('warns about the certificate within 30 days and more strongly once it expired', async () => {
    const h = a.health;
    const cert = (state: string, days: number) => ({ path: '/etc/codeye/cert.pem', state, not_after: '2026-12-31T00:00:00Z', days_remaining: days, subject: 'CN=codeye.example', position: 1, chain_length: 1 });
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: cert('valid', 75), self_recovery: null }) });
    adminTab(a.tabs.service);
    await flush();
    const health = () => document.querySelector('[data-service-health]')!;
    expect(health().querySelector('[data-cert="valid"]')!.textContent).toBe(h.certValid('2026-12-31', 75));
    expect(within(health() as HTMLElement).queryByRole('alert')).toBeNull();
    expect(health().querySelector('[data-self-recovery]')).toBeNull();
    cleanup();
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: cert('expiring', 21), self_recovery: null }) });
    adminTab(a.tabs.service);
    await flush();
    const expiring = health().querySelector('[data-cert="expiring"]')!;
    expect(expiring.getAttribute('role')).toBe('alert');
    expect(expiring.textContent).toContain(h.certExpiring('2026-12-31', 21));
    expect(expiring.textContent).toContain('/etc/codeye/cert.pem');
    expect(expiring.classList.contains('tone-bad')).toBe(false);
    cleanup();
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: cert('expired', -3), self_recovery: null }) });
    adminTab(a.tabs.service);
    await flush();
    const expired = health().querySelector('[data-cert="expired"]')!;
    expect(expired.getAttribute('role')).toBe('alert');
    expect(expired.classList.contains('tone-bad')).toBe(true);
    expect(expired.textContent).toContain(h.certExpired('2026-12-31', 3));
  });

  // TC-1123: the service tab lists the automatic recoveries newest first, a failed one never as recovered, and says when the
  // watch gave up, when the operator's stop turned it off and when the record cannot be read.
  it('lists automatic recoveries with failures and giving up visible', async () => {
    const h = a.health;
    const recovery = {
      recoveries: [
        { noticed_at: '2026-12-10T05:00:00Z', found: ['agent'], unit_result: null, action: 'reload_unit', outcome: 'failed', finished_at: '2026-12-10T05:01:00Z', running_again_at: null, detail: 'still not running: agent' },
        { noticed_at: '2026-12-10T03:00:00Z', found: ['unit_failed', 'postgres', 'controller', 'agent'], unit_result: 'oom-kill', action: 'start_unit', outcome: 'recovered', finished_at: '2026-12-10T03:00:40Z', running_again_at: '2026-12-10T03:00:40Z' },
      ],
      operator_stop: null, gave_up: { at: '2026-12-10T05:20:00Z', reason: 'repeated_failures', attempts: 3 }, record_unreadable: false,
    };
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: null, self_recovery: recovery }) });
    adminTab(a.tabs.service);
    await flush();
    const box = document.querySelector('[data-self-recovery]') as HTMLElement;
    expect(box.querySelector('[data-gave-up]')!.getAttribute('role')).toBe('alert');
    expect(box.querySelector('[data-gave-up]')!.textContent).toContain(h.giveUpReasons.repeated_failures);
    expect(box.querySelector('[data-recovery-failed-count]')!.textContent).toBe(h.failedCount(1));
    const rows = within(within(box).getByRole('table', { name: h.caption })).getAllByRole('row').slice(1);
    expect(rows.map(r => r.getAttribute('data-outcome'))).toEqual(['failed', 'recovered']);
    expect(rows[0]!.textContent).toContain(h.outcomes.failed);
    expect(rows[0]!.textContent).not.toContain(h.outcomes.recovered);
    expect(rows[0]!.textContent).toContain(h.notRunningAgain);
    expect(rows[1]!.textContent).toContain(`${h.found.unit_failed}, PostgreSQL, controller, ${h.found.agent}`);
    expect(rows[1]!.textContent).toContain(h.unitResult('oom-kill'));
    expect(rows[1]!.textContent).toContain(h.outcomes.recovered);
    expect(document.querySelector('[data-cert]')).toBeNull();
    cleanup();
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: null,
      self_recovery: { recoveries: [], operator_stop: { at: '2026-12-10T06:00:00Z', by: 'codeye_stop' }, gave_up: null, record_unreadable: false } }) });
    adminTab(a.tabs.service);
    await flush();
    const quiet = document.querySelector('[data-self-recovery]') as HTMLElement;
    expect(quiet.querySelector('[data-operator-stop]')).not.toBeNull();
    expect(quiet.textContent).toContain(h.recoveryNone);
    expect(within(quiet).queryByRole('table')).toBeNull();
    cleanup();
    await openAdmin({ 'GET /api/v1/admin/settings': () => json(200, { ...SETTINGS, tls: null,
      self_recovery: { recoveries: [], operator_stop: null, gave_up: null, record_unreadable: true } }) });
    adminTab(a.tabs.service);
    await flush();
    const unreadable = document.querySelector('[data-self-recovery]') as HTMLElement;
    expect(within(unreadable).getByRole('alert').textContent).toBe(h.recoveryUnreadable);
    expect(unreadable.textContent).not.toContain(h.recoveryNone);
  });

  it('approves a Git host', async () => {
    let hosts = [{ id: 'gh', kind: 'github', host: 'github.com', api_url: null }];
    const { calls } = await openAdmin({
      'GET /api/v1/admin/providers': () => json(200, { items: hosts }),
      'POST /api/v1/admin/providers': c => {
        const p = { id: 'ghe', kind: 'ghes', host: (c.body as { host: string }).host, api_url: null };
        hosts = [...hosts, p];
        return json(201, p);
      },
    });
    adminTab(a.tabs.providers);
    await flush();
    fireEvent.change(document.getElementById('add-provider-host')!, { target: { value: 'ghe.example.com' } });
    fireEvent.click(document.getElementById('add-provider-submit')!);
    await flush();
    expect(calls.find(c => c.method === 'POST' && c.url === '/api/v1/admin/providers')!.body).toEqual({ host: 'ghe.example.com' });
    expect(screen.getByText(a.providerAdded('ghe.example.com'))).toBeTruthy();
    expect(screen.getByText('ghe.example.com')).toBeTruthy();
  });
});

describe('OpenCode settings', () => {
  const opencode = a.opencode;
  const path = '/api/v1/admin/opencode';
  const defaults = { editable: true, executable: '', config_file: '', credential_file: '', model: '',
    opencode_login: 'managed', opencode_data_dir: '', configured: false, effective_model: null, probe: 'not_probed' };

  it('saves only server paths and the model override, then checks the saved configuration', async () => {
    let settings = { ...defaults, effective_model: null as string | null };
    const { calls } = await openAdmin({
      [`GET ${path}`]: () => json(200, settings),
      [`PUT ${path}`]: c => {
        settings = { ...settings, ...(c.body as object), configured: true, effective_model: 'local/reviewer' };
        return json(200, settings);
      },
      [`POST ${path}/probe`]: () => json(200, { ...settings, probe: 'verified' }),
    });
    expect(calls.some(c => c.url === path)).toBe(false);
    adminTab(a.tabs.opencode);
    await flush();
    const values = { executable: '~/.opencode/bin/opencode', config_file: '/srv/codeye/opencode.jsonc', credential_file: '/srv/codeye/auth.json', model: 'local/reviewer' };
    for (const field of Object.keys(values) as (keyof typeof values)[]) {
      fireEvent.change(screen.getByLabelText(opencode.fields[field].label), { target: { value: values[field] } });
    }
    const probe = screen.getByRole('button', { name: opencode.probe }) as HTMLButtonElement;
    expect(probe.disabled).toBe(true);
    expect(screen.getByText(opencode.unsaved)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    await flush();
    expect(calls.find(c => c.method === 'PUT' && c.url === path)?.body).toEqual({ ...values, opencode_login: 'managed', opencode_data_dir: '' });
    expect(screen.getByText(opencode.saved)).toBeTruthy();
    expect(probe.disabled).toBe(false);
    fireEvent.click(probe);
    await flush();
    expect(calls.find(c => c.method === 'POST' && c.url === `${path}/probe`)?.body).toBeUndefined();
    expect(screen.getByText(`· ${opencode.verified}`)).toBeTruthy();
  });

  it('lists registered models by name and fills the model, and the default config file when that is where they came from', async () => {
    const models = [{ id: 'local/Local LLM', name: 'Local LLM', provider: 'Local', default: true },
      { id: 'local/other', name: 'Other', provider: 'Local', default: false }];
    const { calls } = await openAdmin({
      [`GET ${path}`]: () => json(200, { ...defaults, models, models_source: 'default_config', models_file: '~/.config/opencode/opencode.json' }),
      [`PUT ${path}`]: c => json(200, { ...defaults, ...(c.body as object), models }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.models.fromDefault('~/.config/opencode/opencode.json'))).toBeTruthy();
    fireEvent.change(screen.getByLabelText(opencode.models.label), { target: { value: 'local/Local LLM' } });
    expect((screen.getByLabelText(opencode.fields.model.label) as HTMLInputElement).value).toBe('local/Local LLM');
    expect((screen.getByLabelText(opencode.fields.config_file.label) as HTMLInputElement).value).toBe('~/.config/opencode/opencode.json');
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    await flush();
    expect(calls.find(c => c.method === 'PUT' && c.url === path)?.body)
      .toEqual({ executable: '', config_file: '~/.config/opencode/opencode.json', credential_file: '', model: 'local/Local LLM', opencode_login: 'managed', opencode_data_dir: '' });
  });

  describe('found on the service machine', () => {
    const detected = `${path}/detected`;
    const found = {
      executables: [{ path: '~/.opencode/bin/opencode', version: '2.4.5', support: 'tested' }, { path: '/usr/local/bin/opencode', version: '', support: 'unknown' }],
      config_file: { exists: true, name: 'opencode.json', path: '~/.config/opencode/opencode.json', models_truncated: false,
        models: [{ id: 'local/Local LLM', name: 'Local LLM', provider: 'Local', default: true }, { id: 'local/other', name: 'Other', provider: 'Local', default: false }] },
      login: { store_found: true },
    };

    it('lists what was found, fills one field per action and saves only when asked', async () => {
      const { calls } = await openAdmin({
        [`GET ${path}`]: () => json(200, defaults),
        [`GET ${detected}`]: () => json(200, found),
        [`PUT ${path}`]: c => json(200, { ...defaults, ...(c.body as object), configured: true, effective_model: 'local/Local LLM' }),
      });
      adminTab(a.tabs.opencode);
      await flush();
      const list = screen.getByRole('list', { name: opencode.found.label });
      expect(within(list).getAllByRole('listitem')).toHaveLength(4);
      expect(list.textContent).toContain(opencode.found.version('2.4.5'));
      expect(list.textContent).toContain(opencode.found.support.tested);
      expect(list.textContent).toContain(opencode.found.support.unknown);
      expect(list.textContent).toContain(opencode.found.models(2));
      // Nothing is applied by finding.
      expect(calls.some(c => c.method === 'PUT')).toBe(false);
      const field = (name: 'executable' | 'config_file' | 'model') => (screen.getByLabelText(opencode.fields[name].label) as HTMLInputElement).value;
      expect(field('executable')).toBe('');
      fireEvent.click(screen.getByRole('button', { name: `${opencode.found.use}: ~/.opencode/bin/opencode` }));
      fireEvent.click(screen.getByRole('button', { name: `${opencode.found.use}: ~/.config/opencode/opencode.json` }));
      fireEvent.click(screen.getByRole('button', { name: `${opencode.found.use}: ${opencode.found.login}` }));
      expect(field('executable')).toBe('~/.opencode/bin/opencode');
      expect(field('config_file')).toBe('~/.config/opencode/opencode.json');
      expect(field('model')).toBe('local/Local LLM');
      expect((screen.getByLabelText(opencode.login.label) as HTMLSelectElement).value).toBe('store');
      expect(within(list).getAllByText(opencode.found.inUse)).toHaveLength(3);
      expect(calls.some(c => c.method === 'PUT')).toBe(false);
      fireEvent.click(screen.getByRole('button', { name: opencode.save }));
      await flush();
      expect(calls.find(c => c.method === 'PUT' && c.url === path)?.body).toEqual({ executable: '~/.opencode/bin/opencode',
        config_file: '~/.config/opencode/opencode.json', credential_file: '', model: 'local/Local LLM', opencode_login: 'store', opencode_data_dir: '' });
      // Typing a path by hand still works.
      fireEvent.change(screen.getByLabelText(opencode.fields.executable.label), { target: { value: '/opt/oc/opencode' } });
      expect(field('executable')).toBe('/opt/oc/opencode');
    });

    it('does not replace a model the administrator already chose and gives a file outside the home no button', async () => {
      await openAdmin({
        [`GET ${path}`]: () => json(200, { ...defaults, model: 'other/chosen' }),
        [`GET ${detected}`]: () => json(200, { ...found, executables: [], login: { store_found: false },
          config_file: { ...found.config_file, path: '' } }),
      });
      adminTab(a.tabs.opencode);
      await flush();
      expect(screen.queryByRole('button', { name: new RegExp(`^${opencode.found.use}:`) })).toBeNull();
      expect(screen.getByText(opencode.found.outsideHome, { exact: false })).toBeTruthy();
    });

    it('says in one line that nothing was found, with the one help link', async () => {
      await openAdmin({
        [`GET ${path}`]: () => json(200, defaults),
        [`GET ${detected}`]: () => json(200, { executables: [], config_file: { exists: false, models: [], models_truncated: false }, login: { store_found: false } }),
      });
      adminTab(a.tabs.opencode);
      await flush();
      expect(screen.getByText(opencode.found.none, { exact: false })).toBeTruthy();
      expect(screen.queryByRole('list', { name: opencode.found.label })).toBeNull();
      // The screen's one help link (beside the title) opens the connection guide; the line adds none.
      expect(screen.getAllByRole('link', { name: t.help.label }).map(l => l.getAttribute('href'))).toEqual([t.help.adminOpenCode]);
    });

    it('shows nothing when the reading fails and nothing for an installation set on the server', async () => {
      await openAdmin({
        [`GET ${path}`]: () => json(200, defaults),
        [`GET ${detected}`]: () => json(503, { code: 'UNAVAILABLE', message: 'x', retryable: true }),
      });
      adminTab(a.tabs.opencode);
      await flush();
      expect(screen.queryByRole('button', { name: opencode.found.refresh })).toBeNull();
      expect(screen.queryByText(opencode.found.none, { exact: false })).toBeNull();
      expect(screen.getByLabelText(opencode.fields.executable.label)).toBeTruthy();
    });

    it('is not asked for when the settings are not editable', async () => {
      const { calls } = await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, editable: false }) });
      adminTab(a.tabs.opencode);
      await flush();
      expect(calls.some(c => c.url === detected)).toBe(false);
      expect(screen.queryByRole('button', { name: opencode.found.refresh })).toBeNull();
    });

    it('looks again on request', async () => {
      let n = 0;
      const { calls } = await openAdmin({
        [`GET ${path}`]: () => json(200, defaults),
        [`GET ${detected}`]: () => json(200, n++ === 0 ? { ...found, executables: [] } : found),
      });
      adminTab(a.tabs.opencode);
      await flush();
      expect(screen.queryByRole('button', { name: `${opencode.found.use}: ~/.opencode/bin/opencode` })).toBeNull();
      fireEvent.click(screen.getByRole('button', { name: opencode.found.refresh }));
      await flush();
      expect(screen.getByRole('button', { name: `${opencode.found.use}: ~/.opencode/bin/opencode` })).toBeTruthy();
      expect(calls.filter(c => c.url === detected)).toHaveLength(2);
    });
  });

  it('chooses how the calls reach the login, shows the data directory for store only, and names an expired login', async () => {
    let settings: Record<string, unknown> = { ...defaults };
    const { calls } = await openAdmin({
      [`GET ${path}`]: () => json(200, settings),
      [`PUT ${path}`]: c => { settings = { ...settings, ...(c.body as object), configured: true, effective_model: 'openai/gpt-6.2-sol' }; return json(200, settings); },
      [`POST ${path}/probe`]: () => json(200, { ...settings, probe: 'failed', reason: 'model_auth_failed' }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    const select = screen.getByLabelText(opencode.login.label) as HTMLSelectElement;
    expect(Array.from(select.options).map(o => o.value)).toEqual(['managed', 'store', 'home']);
    expect(select.value).toBe('managed');
    expect(screen.queryByLabelText(opencode.login.dataDir.label)).toBeNull();
    fireEvent.change(select, { target: { value: 'store' } });
    expect(screen.getByText(opencode.login.help.store)).toBeTruthy();
    fireEvent.change(screen.getByLabelText(opencode.login.dataDir.label), { target: { value: 'data/relative' } });
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    expect(screen.getByRole('alert').textContent).toContain(opencode.badPath(opencode.login.dataDir.label));
    expect(calls.some(c => c.method === 'PUT' && c.url === path)).toBe(false);
    fireEvent.change(screen.getByLabelText(opencode.login.dataDir.label), { target: { value: '/srv/oc-data' } });
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    await flush();
    expect(calls.find(c => c.method === 'PUT' && c.url === path)?.body)
      .toMatchObject({ opencode_login: 'store', opencode_data_dir: '/srv/oc-data' });
    // Another mode drops the directory: it belongs to the store mode alone.
    fireEvent.change(screen.getByLabelText(opencode.login.label), { target: { value: 'home' } });
    expect(screen.queryByLabelText(opencode.login.dataDir.label)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    await flush();
    expect(calls.filter(c => c.method === 'PUT' && c.url === path).at(-1)?.body).toMatchObject({ opencode_login: 'home', opencode_data_dir: '' });
    fireEvent.click(screen.getByRole('button', { name: opencode.probe }));
    await flush();
    expect(screen.getByText(opencode.login.authFailed)).toBeTruthy();
  });

  it('names what the model provider answered a failed connection check, and nothing more', async () => {
    const failed = { ...defaults, configured: true, effective_model: 'local/Local LLM', probe: 'failed', reason: 'model_unavailable' };
    await openAdmin({
      [`GET ${path}`]: () => json(200, { ...failed, provider_status: 530, provider_error: 'provider.internal' }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.providerAnswer(530, 'provider.internal'))).toBeTruthy();
    expect(screen.getByText(opencode.providerAnswer(530, 'provider.internal')).textContent).toBe('모델 공급자가 HTTP 530(provider.internal)로 답했습니다.');
    expect(screen.getByText(opencode.reasons.model_unavailable)).toBeTruthy();
  });

  it('shows no provider answer for a check that failed without one or with a type outside the list', async () => {
    for (const providerError of ['<b>bad</b>', 'provider.network']) {
      await openAdmin({
        [`GET ${path}`]: () => json(200, { ...defaults, configured: true, effective_model: 'local/Local LLM', probe: 'failed', reason: 'model_timeout', provider_error: providerError }),
      });
      adminTab(a.tabs.opencode);
      await flush();
      expect(screen.queryByText(/모델 공급자가/)).toBeNull();
      expect(screen.getByText(opencode.reasons.model_timeout)).toBeTruthy();
      cleanup();
    }
  });

  it('names an unlisted error type as other', async () => {
    await openAdmin({
      [`GET ${path}`]: () => json(200, { ...defaults, configured: true, effective_model: 'local/Local LLM', probe: 'failed', reason: 'model_unavailable', provider_status: 502, provider_error: 'other' }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.providerAnswer(502, 'other')).textContent).toBe('모델 공급자가 HTTP 502(other)로 답했습니다.');
  });

  it('sends the saved login mode and data directory with a save that changes something else', async () => {
    const saved = { ...defaults, opencode_login: 'store', opencode_data_dir: '/srv/oc-data', model: 'openai/gpt-6.2-sol', configured: true, effective_model: 'openai/gpt-6.2-sol' };
    const { calls } = await openAdmin({
      [`GET ${path}`]: () => json(200, saved),
      [`PUT ${path}`]: c => json(200, { ...saved, ...(c.body as object) }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    fireEvent.change(screen.getByLabelText(opencode.fields.model.label), { target: { value: 'openai/gpt-6.2-terra' } });
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    await flush();
    expect(calls.find(c => c.method === 'PUT' && c.url === path)?.body)
      .toMatchObject({ model: 'openai/gpt-6.2-terra', opencode_login: 'store', opencode_data_dir: '/srv/oc-data' });
  });

  it('says so when no model is registered or the file cannot be read', async () => {
    await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, models: [], models_source: 'none' }) });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.models.empty)).toBeTruthy();
    cleanup();
    await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, models: [], models_source: 'config_file', models_error: 'unreadable' }) });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.models.error)).toBeTruthy();
  });

  it('keeps the model list label for a control that exists, cuts long names with the full name in the title, and says when the list was cut', async () => {
    await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, models: [], models_source: 'none' }) });
    adminTab(a.tabs.opencode);
    await flush();
    // Nothing to pick from: the label is not bound to a missing control.
    expect(document.querySelector(`label[for$="-registered"]`)).toBeNull();
    expect(document.querySelector('[id$="-registered"]')).toBeNull();
    cleanup();
    const long = `local/${'Long Model Name '.repeat(8).trim()}`;
    const models = [{ id: long, name: 'Long', provider: 'Local', default: false }];
    await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, models, models_source: 'default_config', models_file: 'opencode.json', models_truncated: true }) });
    adminTab(a.tabs.opencode);
    await flush();
    const select = screen.getByLabelText(opencode.models.label) as HTMLSelectElement;
    expect(select.id.endsWith('-registered')).toBe(true);
    const option = Array.from(select.options).find(o => o.value === long)!;
    expect(option.title).toContain(long);
    expect(option.textContent!.length).toBeLessThan(option.title.length);
    expect(screen.getByText(opencode.models.truncated)).toBeTruthy();
    // A default file outside the home arrives as a base name: picking a model does not paste it as a path.
    expect(screen.getByText(opencode.models.fromElsewhere('opencode.json'))).toBeTruthy();
    fireEvent.change(select, { target: { value: long } });
    expect((screen.getByLabelText(opencode.fields.config_file.label) as HTMLInputElement).value).toBe('');
  });

  it('explains invalid path input and a failed probe without echoing raw diagnostics', async () => {
    const { calls } = await openAdmin({
      [`GET ${path}`]: () => json(200, defaults),
      [`POST ${path}/probe`]: () => json(200, { ...defaults, configured: true, probe: 'failed', reason: 'model_auth_failed' }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    const credential = screen.getByLabelText(opencode.fields.credential_file.label);
    fireEvent.change(credential, { target: { value: 'relative/auth.json' } });
    fireEvent.click(screen.getByRole('button', { name: opencode.save }));
    expect(screen.getByRole('alert').textContent).toContain(opencode.badPath(opencode.fields.credential_file.label));
    expect(calls.some(c => c.method === 'PUT' && c.url === path)).toBe(false);
    fireEvent.change(credential, { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: opencode.probe }));
    await flush();
    expect(screen.getByText(opencode.reasons.model_auth_failed!)).toBeTruthy();
  });

  it('explains read-only deployments and prevents changes or probes', async () => {
    const { calls } = await openAdmin({ [`GET ${path}`]: () => json(200, { ...defaults, editable: false }) });
    adminTab(a.tabs.opencode);
    await flush();
    expect(screen.getByText(opencode.readOnly)).toBeTruthy();
    expect((screen.getByLabelText(opencode.fields.executable.label) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: opencode.save }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: opencode.probe }) as HTMLButtonElement).disabled).toBe(true);
    expect(calls.filter(c => c.url.startsWith(path)).map(c => c.method)).toEqual(['GET']);
  });
});

describe('server audit log', () => {
  it('filters by time range, actor, action and project, and validates the inputs first', async () => {
    const { calls } = await openAdmin();
    adminTab(a.tabs.audit);
    await flush();
    const au = t.accounts.audit;
    const audit = () => calls.filter(c => c.url.startsWith('/api/v1/audit')).map(c => c.url);
    expect(audit()).toEqual(['/api/v1/audit']);
    fireEvent.change(screen.getByLabelText(au.project), { target: { value: 'not-a-uuid' } });
    fireEvent.click(screen.getByRole('button', { name: au.apply }));
    await flush();
    expect(screen.getByRole('alert').textContent).toBe(au.projectInvalid);
    expect(audit()).toHaveLength(1);
    fireEvent.change(screen.getByLabelText(au.since), { target: { value: '2026-11-19T10:00' } });
    fireEvent.change(screen.getByLabelText(au.until), { target: { value: '2026-11-19T09:00' } });
    fireEvent.change(screen.getByLabelText(au.project), { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: au.apply }));
    expect(screen.getByRole('alert').textContent).toBe(au.rangeInvalid);
    fireEvent.change(screen.getByLabelText(au.until), { target: { value: '2026-11-20T09:00' } });
    fireEvent.change(screen.getByLabelText(au.actor), { target: { value: ERIN.id } });
    fireEvent.change(screen.getByLabelText(au.action), { target: { value: 'auth.login_failed' } });
    fireEvent.change(screen.getByLabelText(au.project), { target: { value: '3F7C2E19-8A4B-4D6E-9F01-B2C3D4E5F6A7' } });
    fireEvent.click(screen.getByRole('button', { name: au.apply }));
    await flush();
    const url = new URL(audit().at(-1)!, 'http://x');
    expect(url.searchParams.get('since')).toBe(new Date('2026-11-19T10:00').toISOString());
    expect(url.searchParams.get('until')).toBe(new Date('2026-11-20T09:00').toISOString());
    expect(url.searchParams.get('actor')).toBe(ERIN.id);
    expect(url.searchParams.get('action')).toBe('auth.login_failed');
    expect(url.searchParams.get('project')).toBe('3f7c2e19-8a4b-4d6e-9f01-b2c3d4e5f6a7');
    fireEvent.click(screen.getByRole('button', { name: au.clear }));
    await flush();
    expect(audit().at(-1)).toBe('/api/v1/audit');
  });

  it('shows unknown actions and actor kinds raw instead of guessing', async () => {
    await openAdmin({
      'GET /api/v1/audit': () => json(200, { items: [{
        id: '9', occurred_at: '2026-11-19T09:00:00Z', actor_kind: 'robot', actor_user_id: null, actor_username: null, actor_node_id: null,
        action: 'future.thing', target_type: null, target_id: null, project_id: null, request_id: null, detail: {},
      }], next_cursor: null }),
    });
    adminTab(a.tabs.audit);
    await flush();
    const row = within(screen.getByRole('table', { name: t.accounts.audit.caption })).getAllByRole('row')[1]!;
    expect(row.textContent).toContain(t.accounts.audit.actionUnknown('future.thing'));
    expect(row.textContent).toContain(t.accounts.audit.actorUnknown('robot'));
  });
});

describe('admin runtime paths', () => {
  const route = '/api/v1/admin/runtime-paths';
  const settings = { editable: true, auto_detect: true, paths: { go: '/opt/go/bin/go' }, automatic_paths: { java: '/usr/bin/java' } };

  it('saves only changed tools and restores automatic selection when cleared', async () => {
    const { calls } = await openAdmin({
      ['GET ' + route]: () => json(200, settings),
      ['PATCH ' + route]: c => {
        const java = (c.body as { paths: { java: string } }).paths.java;
        return json(200, { ...settings, paths: java ? { ...settings.paths, java: java + '/bin/java' } : settings.paths });
      },
    });
    adminTab(a.tabs.runtimes);
    await flush();
    const jdk = screen.getByLabelText('JDK') as HTMLInputElement;
    const save = screen.getByRole('button', { name: t.runtimePaths.save });
    expect(screen.getByText('/usr/bin/java')).toBeTruthy();
    fireEvent.change(jdk, { target: { value: '/opt/jdk-21' } });
    fireEvent.click(save);
    await flush();
    expect(jdk.value).toBe('/opt/jdk-21/bin/java');
    fireEvent.change(jdk, { target: { value: '' } });
    fireEvent.click(save);
    await flush();
    expect(jdk.value).toBe('');
    expect(calls.filter(c => c.method === 'PATCH' && c.url === route).map(c => c.body))
      .toEqual([{ paths: { java: '/opt/jdk-21' } }, { paths: { java: '' } }]);
  });

  it('shows the node configuration instructions on a standalone controller', async () => {
    await openAdmin({ ['GET ' + route]: () => json(200, { ...settings, editable: false, paths: {}, automatic_paths: {} }) });
    adminTab(a.tabs.runtimes);
    await flush();
    expect(screen.getByText(t.runtimePaths.readOnly)).toBeTruthy();
    expect(screen.queryByRole('button', { name: t.runtimePaths.save })).toBeNull();
  });
});

describe('admin retention', () => {
  it('shows the retention settings, the latest controller and node sweeps and what waits, from the server\'s numbers', async () => {
    const { calls } = await openAdmin();
    expect(calls.some(c => c.url === '/api/v1/admin/retention')).toBe(false);
    adminTab(a.tabs.service);
    await flush();
    const r = t.retention;
    const panel = screen.getByRole('region', { name: r.title });
    expect(panel.textContent).toContain(r.settings(r.modes.report, 24, 30));
    expect(panel.textContent).toContain(r.reportHint);
    expect(panel.textContent).toContain(r.counts('report', 1840, '700 MiB', 0, '0 B', 0));
    expect(panel.textContent).toContain(r.node('build-1'));
    expect(panel.textContent).toContain(r.counts('apply', 11, '2.5 GiB', 11, '2.5 GiB', 0));
    expect(panel.textContent).toContain(r.reasons.controller_unreachable);
    expect(panel.textContent).toContain(r.more);
    // Old directories kept because they cannot be shown confirmed are counted (not snapshots_kept_*).
    expect(panel.textContent).toContain(r.keptOld(3));
    expect(panel.textContent).toContain(r.files(2, 1));
    expect(panel.textContent).toContain(r.deletions(1, 0));
  });

  it('says when the retention state cannot be read and reads it again on request', async () => {
    let fail = true;
    const { calls } = await openAdmin({ 'GET /api/v1/admin/retention': () => (fail ? apiError(500, 'INTERNAL') : json(200, { ...RETENTION, controller: null, nodes: [] })) });
    adminTab(a.tabs.service);
    await flush();
    expect(screen.getAllByRole('alert').some(x => x.textContent!.includes(t.retention.loadFailed))).toBe(true);
    fail = false;
    fireEvent.click(screen.getByRole('button', { name: t.retention.reload }));
    await flush();
    expect(calls.filter(c => c.url === '/api/v1/admin/retention')).toHaveLength(2);
    expect(screen.getByText(t.retention.never)).toBeTruthy();
    expect(screen.getByText(t.retention.noNodes)).toBeTruthy();
  });
});

// TC-1077: each administrator tab opens with one help link beside the title (the tab's guide section);
// the line that the role opens no project stays under the title; the limits and failures of the tab
// stay in view while the side explanations are in the guide or folded.
describe('administrator tabs with their help link', () => {
  const links = () => screen.getAllByRole('link', { name: t.help.label }).map(l => l.getAttribute('href'));
  it('every tab has exactly its own help link and keeps the no-project-access line in view', async () => {
    await openAdmin({ 'GET /api/v1/admin/runtime-paths': () => json(200, { editable: true, auto_detect: true, paths: {}, automatic_paths: {} }),
      'GET /api/v1/admin/opencode': () => json(200, { editable: true, executable: '', config_file: '', credential_file: '', model: '', opencode_login: 'managed', opencode_data_dir: '', configured: false, effective_model: null, probe: 'not_probed' }),
      'GET /api/v1/admin/opencode/detected': () => json(200, { executables: [], config_file: { exists: false, models: [] }, login: { store_found: false } }) });
    const help = { users: t.help.adminUsers, service: t.help.adminService, runtimes: t.help.adminRuntimes, opencode: t.help.adminOpenCode, providers: t.help.adminProviders, audit: t.help.adminAudit };
    for (const [tab, href] of Object.entries(help)) {
      adminTab(a.tabs[tab as keyof typeof help]);
      await flush();
      expect(links()).toEqual([href]);
      expect(inView(screen.getByText(a.noProjectAccess))).toBe(true);
    }
  });

  it('the long forms use the shared form layout and keep their hints to one input-format line', async () => {
    await openAdmin({ 'GET /api/v1/admin/runtime-paths': () => json(200, { editable: true, auto_detect: true, paths: {}, automatic_paths: {} }),
      'GET /api/v1/admin/opencode': () => json(200, { editable: true, executable: '', config_file: '', credential_file: '', model: '', opencode_login: 'managed', opencode_data_dir: '', configured: false, effective_model: null, probe: 'not_probed' }),
      'GET /api/v1/admin/opencode/detected': () => json(200, { executables: [], config_file: { exists: false, models: [] }, login: { store_found: false } }) });
    for (const tab of ['users', 'runtimes', 'opencode', 'providers'] as const) {
      adminTab(a.tabs[tab]);
      await flush();
      expect(document.querySelectorAll('.form-grid').length).toBeGreaterThan(0);
    }
    // Providers: the host hint is one line of what to type; what an approved host allows is in the guide.
    expect(screen.getByText(a.addProviderHelp)).toBeTruthy();
    adminTab(a.tabs.opencode);
    await flush();
    // The connection state comes first in the reading order, then the form beside it.
    const side = document.querySelector('.form-with-side')!;
    expect(side.firstElementChild!.tagName).not.toBe('FORM');
    expect(side.querySelector(':scope > form.form-grid')).not.toBeNull();
    expect(screen.getByText(a.opencode.fields.config_file.help)).toBeTruthy();
  });

  it('service: the sweep failure, its reason and the counts stay in view; what the sweep keeps is folded', async () => {
    await openAdmin();
    adminTab(a.tabs.service);
    await flush();
    const intro = document.querySelector<HTMLDetailsElement>('details[data-retention-intro]')!;
    expect(intro.open).toBe(false);
    expect(inView(intro.querySelector('summary')!)).toBe(true);
    expect(inView(screen.getByText(t.retention.intro))).toBe(false);
    expect(inView(screen.getByText(t.retention.reasons.controller_unreachable!))).toBe(true);
    expect(inView(screen.getByText(t.retention.files(2, 1)))).toBe(true);
  });

  it('users: a disabled account keeps its marker in view', async () => {
    await openAdmin({ 'GET /api/v1/admin/users': () => json(200, { items: [DANA, user({ id: ERIN.id, username: 'erin', display_name: 'Erin', disabled: true, disabled_at: '2026-11-20T00:00:00Z' })], next_cursor: null }) });
    await flush();
    expect(inView(screen.getAllByText(a.badgeDisabled, { exact: false })[0]!)).toBe(true);
  });

  it('providers: a missing platform token and the limits of the check stay in view', async () => {
    await openAdmin();
    adminTab(a.tabs.providers);
    await flush();
    expect(inView(screen.getByText(githubCredentialsKo.limits))).toBe(true);
    expect(inView(screen.getByText(githubCredentialsKo.valueHidden))).toBe(true);
    expect(inView(screen.getAllByText(githubCredentialsKo.states.missing!, { exact: false })[0]!)).toBe(true);
  });
});

// TC-1078: the OpenCode connection. The login mode that runs the service account's own OpenCode
// settings, plugins and MCP servers says so in view, and a failed connection check keeps its reason
// in view; the connection guide is the screen's one help link.
describe('OpenCode connection markers', () => {
  it('keeps the home login mode warning and a failed check in view', async () => {
    await openAdmin({
      'GET /api/v1/admin/opencode': () => json(200, { editable: true, executable: '/usr/local/bin/opencode', config_file: '', credential_file: '', model: 'local/local-llm',
        opencode_login: 'home', opencode_data_dir: '', configured: true, effective_model: 'local/local-llm', probe: 'failed', reason: 'model_auth_failed' }),
      'GET /api/v1/admin/opencode/detected': () => json(200, { executables: [{ path: '/usr/local/bin/opencode', version: '1.0.0', support: 'untested' }], config_file: { exists: false, models: [] }, login: { store_found: true } }),
    });
    adminTab(a.tabs.opencode);
    await flush();
    const warning = screen.getByText(a.opencode.login.help.home);
    expect(inView(warning)).toBe(true);
    expect(warning.closest('details')).toBeNull();
    expect(inView(screen.getByText(a.opencode.found.support.untested!, { exact: false }))).toBe(true);
    expect(screen.getAllByRole('link', { name: t.help.label }).map(l => l.getAttribute('href'))).toEqual([t.help.adminOpenCode]);
    expect(inView(screen.getByText(a.opencode.failed, { exact: false }))).toBe(true);
    // With a login of the service account the reason says to sign in again there.
    expect(inView(screen.getByText(a.opencode.login.authFailed))).toBe(true);
  });
});
