// @vitest-environment jsdom
// @ts-expect-error TS2591
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createApi } from './api';
import { GitHubPermissions, ProjectCapabilities } from './GitHubPermissions';
import type { GitHubPermissionCheck, ProjectGitHubPermissions } from './githubCredentials';
import { githubCredentialsKo, githubPermissionsKo as p } from './locales/github-credentials-ko';
import { ko } from './locales/ko';
import { apiError, json, mockFetch, type Handler } from './test-utils';

afterEach(cleanup);

// The codes the server can send, read from the constants of its source.
const constants = (file: string, prefix: string): string[] =>
  [...(readFileSync(`../internal/${file}`, 'utf8') as string).matchAll(new RegExp(`\\b${prefix}[A-Z][A-Za-z]*\\s*=\\s*"([a-z_]+)"`, 'g'))].map(m => m[1]!);

// TC-1886: every code of the check has words on the screen; one without them would be shown as it is.
describe('the words of the permission check', () => {
  // How a request to GitHub can fail. A refused token is answered as token_refused instead.
  const failures = constants('github/client.go', 'Kind').filter(kind => kind !== 'github_unauthorized');
  const reasons = [...constants('github/permissions.go', 'Reason'), ...failures];
  // A project's own reasons: a credential it needs could not be used at all.
  const unusable = [...constants('nodeproto/nodeproto.go', 'ReasonGitPersonalToken'), ...constants('httpapi/github_permissions.go', 'credentialFile')];

  it.each([
    ['reasons', reasons, p.reasons, 18],
    ['states', constants('github/permissions.go', 'State'), p.states, 4],
    ['token kinds', constants('github/permissions.go', 'Token'), p.tokenKinds, 5],
    ['capabilities', constants('github/permissions.go', 'Cap'), p.capabilities, 6],
    ['results of checking a stored token', [...constants('httpapi/github_credentials.go', 'check'), ...failures], githubCredentialsKo.results, 9],
  ] as [string, string[], Record<string, unknown>, number][])('has words for all %s', (_, codes, words, atLeast) => {
    expect(codes.length).toBeGreaterThanOrEqual(atLeast);
    expect(codes.filter(code => !Object.hasOwn(words, code))).toEqual([]);
  });

  it('shows no code as the reason of a project capability', () => {
    expect(unusable).toEqual(expect.arrayContaining(['git_personal_token_unavailable', 'git_personal_token_owner_disabled', 'credential_file_unreadable']));
    for (const reason of [...reasons, ...unusable]) {
      const result: ProjectGitHubPermissions = {
        host: 'github.com', repository: 'acme/widget', unavailable_reason: null, checked_at: null,
        capabilities: [{ name: 'read_contents', state: 'not_checked', reason, credential: 'platform' }],
      };
      const { container, unmount } = render(<ProjectCapabilities result={result} account={null} />);
      expect(container.querySelector('li p + p')!.textContent).toMatch(/[가-힣]/);
      expect(container.textContent).not.toContain(reason);
      unmount();
    }
  });
});

// TC-1887: the administrator's check of what the platform credential may do on a repository.
describe('the permission check of the administrator', () => {
  const answered = (state: string, reason: string): GitHubPermissionCheck => ({
    host: 'github.com', repository: 'acme/widget', checked_at: '2026-12-03T09:00:00Z', token_kind: 'other', scopes: null, account: 'octo', installation: null,
    capabilities: Object.keys(p.capabilities).map(name => ({ name, state, reason })),
  });
  function mount(...answers: Handler[]) {
    const m = mockFetch(call => answers.shift()!(call));
    let forbidden = 0;
    render(<GitHubPermissions api={createApi({ fetch: m.fetch })} hosts={['github.com']} onForbidden={() => { forbidden++; }} />);
    return { calls: m.calls, forbidden: () => forbidden };
  }
  const check = (repository: string) => {
    fireEvent.change(screen.getByLabelText(p.repository), { target: { value: repository } });
    fireEvent.click(screen.getByRole('button', { name: p.submit }));
  };
  const table = () => screen.findByRole('table', { name: p.caption('github.com/acme/widget') });
  const rows = () => [...document.querySelectorAll<HTMLElement>('tr[data-capability]')];

  it('says what is possible and nothing of a loss when everything is granted', async () => {
    const { calls } = mount(() => json(200, answered('granted', 'read_request_succeeded')));
    check('acme/widget');
    await table();
    expect(calls.map(c => `${c.method} ${c.url}`)).toEqual(['GET /api/v1/admin/github-credentials/permissions?host=github.com&repository=acme%2Fwidget']);
    expect(rows().map(row => row.dataset.capability)).toEqual(Object.keys(p.capabilities));
    for (const row of rows()) {
      const [, state, loss] = within(row).getAllByRole('cell');
      expect(state!.textContent).toBe(p.states.granted! + p.reasons.read_request_succeeded!);
      expect(loss!.textContent).toBe('');
    }
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says why GitHub refused and what is lost, and only why when the check stopped', async () => {
    mount(() => json(200, answered('missing', 'token_refused')), () => json(200, answered('not_checked', 'github_body_too_large')));
    check('acme/widget');
    await table();
    for (const row of rows()) {
      const [, state, loss] = within(row).getAllByRole('cell');
      expect(state!.textContent).toBe(p.states.missing! + p.reasons.token_refused!);
      // No permission to grant: the token itself has to change.
      expect(loss!.textContent).toBe(p.capabilities[row.dataset.capability!]!.lose);
    }
    check('acme/widget');
    await waitFor(() => expect(rows()[0]!.dataset.state).toBe('not_checked'));
    for (const row of rows()) {
      const [, state, loss] = within(row).getAllByRole('cell');
      expect(state!.textContent).toBe(p.states.not_checked! + p.reasons.github_body_too_large!);
      expect(loss!.textContent).toBe('');
    }
  });

  it('asks nothing for a name that is not OWNER/REPO until it is corrected', async () => {
    const { calls } = mount(() => json(200, answered('granted', 'read_request_succeeded')));
    const field = screen.getByLabelText(p.repository);
    for (const name of ['acme', 'acme/', '/widget', 'acme/widget/pulls', 'acme/wid get', 'https://github.com/acme/widget']) {
      check(name);
      expect(screen.getByRole('alert').textContent).toBe(p.repositoryInvalid);
      expect(field.getAttribute('aria-invalid')).toBe('true');
      expect(field.getAttribute('aria-describedby')).toBe(screen.getByRole('alert').id);
    }
    expect(calls).toHaveLength(0);
    check(' acme/widget ');
    expect(screen.queryByRole('alert')).toBeNull();
    await table();
    expect(calls).toHaveLength(1);
  });

  it('shows a server error as a failed check without the earlier answer, and can be asked again', async () => {
    const granted = () => json(200, answered('granted', 'read_request_succeeded'));
    const { calls, forbidden } = mount(granted, () => apiError(500, 'INTERNAL', 'pq: connection refused'), () => 'network', granted);
    check('acme/widget');
    await table();
    for (const text of [ko.errors.server, ko.errors.network]) {
      check('acme/widget');
      await waitFor(() => expect(screen.getByRole('alert').textContent).toContain(`${p.failed} ${text}`));
      expect(screen.getByRole('alert').textContent).not.toContain('pq:');
      expect(rows()).toHaveLength(0);
    }
    check('acme/widget');
    await table();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(calls).toHaveLength(4);
    expect(forbidden()).toBe(0);
  });

  it('leaves the administrator area when the role is gone', async () => {
    const { forbidden } = mount(() => apiError(403, 'FORBIDDEN'));
    check('acme/widget');
    await waitFor(() => expect(forbidden()).toBe(1));
    expect(rows()).toHaveLength(0);
  });
});
