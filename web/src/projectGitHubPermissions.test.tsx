// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import accounts from '../../examples/accounts.json';
import { createApi, type Project, type Setup } from './api';
import { parseProjectGitHubPermissions } from './githubCredentials';
import { githubPermissionsKo as p, projectGitHubPermissionsKo as own } from './locales/github-credentials-ko';
import { ko } from './locales/ko';
import { ProjectSettings } from './ProjectSettings';
import { apiError, json, mockFetch, PROJECT, type Handler } from './test-utils';

afterEach(cleanup);

// The documented answers (examples/accounts.json): a personal token that reads and the platform's
// that writes, the platform's alone, an unusable personal token without a platform one, no GitHub repository.
const [MIXED, PLATFORM, UNUSABLE, NOT_GITHUB] = accounts.project_github_permissions;
const GIT = { kind: 'git', repository_url: 'https://github.com/acme/widget' };
const SETUP = { github_connections: [{ enabled: true, host: 'github.com', token: true, account: 'octo-platform', source: null, reason: null }] } as unknown as Setup;

function mount(answer: Handler, over: Record<string, unknown> = {}, setup: Setup | null = SETUP) {
  const m = mockFetch(answer);
  let forbidden = 0;
  const project = { ...PROJECT, source: GIT, archived_at: null, ...over } as unknown as Project;
  render(<ProjectSettings api={createApi({ fetch: m.fetch })} project={project} setup={setup} onChanged={() => {}} onDeleted={() => {}} onForbidden={() => { forbidden++; }} />);
  return { calls: m.calls, forbidden: () => forbidden };
}
const place = () => screen.queryByRole('region', { name: own.title });
const press = () => fireEvent.click(within(place()!).getByRole('button', { name: p.submit }));
const item = (name: string) => document.querySelector<HTMLElement>(`li[data-capability="${name}"]`)!;

// TC-1844: the settings tab asks GitHub only when its manager presses the button, and shows each
// capability with whose credential does it; only what is not granted says what is lost and where to act.
describe('the GitHub permissions of the settings tab', () => {
  it('asks when the button is pressed and lists what works and what does not', async () => {
    const { calls } = mount(() => json(200, MIXED));
    expect(calls).toHaveLength(0);
    press();
    const list = await screen.findByRole('list', { name: own.listLabel('github.com/acme/widget') });
    expect(calls.map(c => `${c.method} ${c.url}`)).toEqual(['GET /api/v1/projects/p1/github-permissions']);
    expect(within(list).getAllByRole('listitem').map(li => li.dataset.capability)).toEqual(Object.keys(p.capabilities));

    const { personal, platform } = ko.runs.sourceCredentials as Record<string, string>;
    // Granted: one line.
    expect(item('read_contents').textContent).toBe(`${p.capabilities.read_contents!.name} ${p.states.granted} ${own.usedBy(personal!)}`);
    // Refused: why, what is lost and where it is granted.
    const pulls = item('read_pull_requests').textContent!;
    for (const text of [p.states.missing!, p.reasons.github_forbidden!, p.capabilities.read_pull_requests!.lose, p.grantHere(p.capabilities.read_pull_requests!.grant), own.usedBy(personal!)]) expect(pulls).toContain(text);
    // Unknown is never shown as possible.
    const comments = item('write_pull_request_comments').textContent!;
    for (const text of [p.states.unknown!, p.notGranted, p.ifMissing(p.capabilities.write_pull_request_comments!.lose), own.usedBy(platform!)]) expect(comments).toContain(text);
    expect(comments).not.toContain(p.states.granted);
    expect(item('read_contents').querySelector('.badge')!.className).toBe('badge tone-ok');
    expect(item('read_pull_requests').querySelector('.badge')!.className).toBe('badge tone-bad');
    expect(item('write_pull_request_comments').querySelector('.badge')!.className).toBe('badge tone-warn');
    // Each credential that lacks something says once where it is changed.
    expect(place()!.textContent).toContain(own.platformWhere('octo-platform'));
    expect(place()!.textContent).toContain(own.personalWhere);
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('says nothing about changing a token when everything is granted', async () => {
    mount(() => json(200, PLATFORM));
    press();
    await screen.findByRole('list', { name: own.listLabel('github.com/acme/widget') });
    expect(place()!.textContent).not.toContain(own.platformWhere('octo-platform'));
    expect(place()!.textContent).not.toContain(own.personalWhere);
  });

  it('names an unusable personal token and a missing platform token instead of a permission to grant', async () => {
    mount(() => json(200, UNUSABLE), {}, null);
    press();
    await screen.findByRole('list', { name: own.listLabel('github.com/acme/widget') });
    const code = item('read_contents').textContent!;
    expect(code).toContain(ko.stages.reasonHints.git_personal_token_unavailable);
    expect(code).toContain(p.capabilities.read_contents!.lose);
    expect(code).not.toContain(p.grantHere(p.capabilities.read_contents!.grant));
    expect(item('write_issues').textContent).toContain(p.reasons.no_credential);
    expect(place()!.textContent).toContain(own.platformWhere(null));
  });

  it('says when the project has no GitHub repository to ask about', async () => {
    mount(() => json(200, { ...NOT_GITHUB, host: 'git.example.test', repository: 'acme/widget' }));
    press();
    expect(await within(place()!).findByText(own.notGitHub)).toBeTruthy();
    expect(place()!.querySelector('[data-capability]')).toBeNull();
  });

  it('is not shown for a folder project or to someone who cannot manage the project', () => {
    mount(() => json(200, MIXED), { source: PROJECT.source });
    expect(place()).toBeNull();
    cleanup();
    mount(() => json(200, MIXED), { role: 'viewer', can_manage: false });
    expect(place()).toBeNull();
  });

  it('shows a failed check as a failure and leaves the project when access is gone', async () => {
    const answers = [() => json(200, MIXED), () => apiError(503, 'UNAVAILABLE', 'down', true), () => apiError(403, 'FORBIDDEN')];
    const m = mount(() => answers.shift()!());
    press();
    await screen.findByRole('list', { name: own.listLabel('github.com/acme/widget') });
    press();
    expect((await within(place()!).findByRole('alert')).textContent).toContain(p.failed);
    // The earlier result does not stay beside the failure.
    expect(place()!.querySelector('[data-capability]')).toBeNull();
    press();
    await waitFor(() => expect(m.forbidden()).toBe(1));
  });

  it('refuses an answer without its parts', () => {
    expect(parseProjectGitHubPermissions(MIXED).capabilities).toHaveLength(6);
    for (const bad of [{ ...MIXED, capabilities: null }, { ...MIXED, checked_at: 'yesterday' }, { ...MIXED, capabilities: [{ name: 'write_issues', state: 'granted', reason: 'classic_scope' }] }]) {
      expect(() => parseProjectGitHubPermissions(bad)).toThrow();
    }
  });
});
