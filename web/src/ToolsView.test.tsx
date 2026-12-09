// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { backend, flush, renderApp } from './harness';
import { ko as t } from './locales/ko';
import { toolGroupNames, toolTexts } from './locales/tools-ko';
import { SESSION, inView, json } from './test-utils';

// The tools screen groups the tools by language, puts the groups of the user's projects first and
// open, says what a missing tool costs, and shows the install command to administrators only.

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); window.history.replaceState(null, '', '/'); });

const TOOLS = [
  { name: 'git', status: 'found', version: '2.43.0', path: '/usr/bin/git' },
  { name: 'go', status: 'found', version: '1.27.4', path: '/usr/local/go/bin/go' },
  { name: 'staticcheck', status: 'not_found', hint: '`go install honnef.co/go/tools/cmd/staticcheck@latest`' },
  { name: 'ruff', status: 'found', version: '0.9.1', path: '/opt/ruff' },
  { name: 'eslint', status: 'not_found', hint: '`npm install --prefix ~/tools eslint`' },
  { name: 'cppcheck', status: 'unusable', reason: 'version_too_old', hint: '`sudo apt install cppcheck`' },
  { name: 'cargo', status: 'found', version: '1.88.0', path: '/opt/cargo' },
  { name: 'newtool', status: 'not_found', hint: 'install newtool' },
];
const setup = (over: Record<string, unknown> = {}) => ({
  is_admin: false, service_origin: null, model: { configured: false, id: null, probe: null }, git: { available: true, hosts: ['github.com'] },
  readable_folders: [], analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: true }, git: { send_source_to_model: true, run_build_scripts: false } },
  tools: { schema_version: '0.1', detected_at: '2026-11-19T01:00:00Z', tools: TOOLS }, github_connections: [], offline: false, ...over,
});

function open(answer: Record<string, unknown>, admin = false) {
  const app = renderApp(backend({
    'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: admin }),
    'GET /api/v1/setup': () => json(200, answer),
  }), { hash: '#/tools' });
  return app;
}
const group = (key: keyof typeof toolGroupNames) => document.querySelector<HTMLDetailsElement>(`details[data-group="${key}"]`)!;
const order = () => [...document.querySelectorAll<HTMLElement>('details[data-group]')].map(d => d.dataset.group);
const row = (name: string) => document.querySelector<HTMLElement>(`[data-tool="${name}"]`)!;

describe('tools screen', () => {
  it('asks for the languages of the user projects and opens their groups first; the rest stay folded with a count', async () => {
    const { calls } = open(setup({ project_languages: ['go', 'python'] }));
    await flush();
    expect(calls.some(c => c.url === '/api/v1/setup?include=project_languages')).toBe(true);
    expect(order()).toEqual(['go', 'python', 'common', 'javascript', 'cpp', 'rust']);
    expect(group('go').open).toBe(true);
    expect(group('python').open).toBe(true);
    expect(group('common').open).toBe(true);
    expect(group('javascript').open).toBe(false);
    expect(group('go').querySelector('summary')!.textContent).toContain(t.tools.groupYours);
    expect(group('javascript').querySelector('summary')!.textContent).toContain(t.tools.groupCount(0, 1));
    expect(group('go').querySelector('summary')!.textContent).toContain(t.tools.groupCount(1, 2));
  });

  it('gives each tool its purpose and status, and says in words what a missing tool costs (zero is not a pass)', async () => {
    open(setup({ project_languages: ['go'] }));
    await flush();
    expect(row('go').textContent).toContain(toolTexts.go!.purpose);
    expect(row('go').textContent).toContain(t.tools.statuses.found!);
    const missing = row('staticcheck').textContent!;
    expect(missing).toContain(t.tools.statuses.not_found!);
    expect(missing).toContain(toolTexts.staticcheck!.loses);
    expect(missing).toContain(t.tools.zeroIsNotPass);
    expect(row('cppcheck').textContent).toContain(t.tools.statuses.unusable!);
    expect(row('cppcheck').textContent).toContain(toolTexts.cppcheck!.loses);
    // A tool this screen has no words for still shows, under the common group, with its name.
    expect(group('common').contains(row('newtool'))).toBe(true);
    expect(row('newtool').textContent).toContain(t.tools.unknownLoses);
  });

  it('shows the install command to administrators only, folded and copyable', async () => {
    open(setup({ project_languages: ['go'] }));
    await flush();
    expect(row('staticcheck').querySelector('details')).toBeNull();
    expect(document.body.textContent).not.toContain('honnef.co');
    cleanup();
    open(setup({ is_admin: true, project_languages: ['go'] }), true);
    await flush();
    const install = row('staticcheck').querySelector('details')!;
    expect(install.open).toBe(false);
    expect(install.querySelector('summary')!.textContent).toBe(t.tools.installCommand);
    fireEvent.click(install.querySelector('summary')!);
    expect(within(install).getByRole('button', { name: /복사/ })).toBeTruthy();
    expect(install.textContent).toContain('go install honnef.co/go/tools/cmd/staticcheck@latest');
  });

  it('groups by language alone when the server names no languages (an older server, or no reports yet)', async () => {
    open(setup());
    await flush();
    expect(order()).toEqual(['common', 'go', 'python', 'javascript', 'cpp', 'rust']);
    expect([...document.querySelectorAll<HTMLDetailsElement>('details[data-group]')].every(d => d.open)).toBe(true);
    expect(document.querySelector('.tool-group .pill')).toBeNull();
    cleanup();
    open(setup({ project_languages: [] }));
    await flush();
    expect(order()).toEqual(['common', 'go', 'python', 'javascript', 'cpp', 'rust']);
    expect(group('rust').open).toBe(true);
  });

  // TC-1075: the screen's explanation is behind its help link; a missing or unusable tool keeps its
  // status and "zero is not a pass" in view, the folded groups keep their found count on the summary
  // line, and the way to pick up an installed tool is folded.
  it('keeps the missing-tool markers and counts in view while the explanation is folded or in the guide', async () => {
    open(setup({ is_admin: true, project_languages: ['go'] }), true);
    await flush();
    expect(screen.getByRole('link', { name: t.help.label }).getAttribute('href')).toBe(t.help.tools);
    expect(document.querySelector('.page-head p')).toBeNull();
    const js = group('javascript');
    expect(js.open).toBe(false);
    expect(inView(js.querySelector('summary')!)).toBe(true);
    expect(js.querySelector('summary')!.textContent).toContain(t.tools.groupCount(0, 1));
    for (const name of ['staticcheck', 'newtool']) {
      expect(inView(row(name))).toBe(true);
      expect(row(name).textContent).toContain(t.tools.statuses.not_found!);
      expect(row(name).textContent).toContain(t.tools.zeroIsNotPass);
    }
    const addAfter = document.querySelector<HTMLDetailsElement>('details[data-add-after]')!;
    expect(addAfter.open).toBe(false);
    expect(addAfter.querySelector('summary')!.textContent).toBe(t.tools.addAfterTitle);
    expect(inView(screen.getByText(t.tools.addAfter))).toBe(false);
    cleanup();
    // A member sees that the paths are for administrators, in view.
    open(setup({ project_languages: ['go'] }));
    await flush();
    expect(inView(screen.getByText(t.tools.pathsAdminOnly))).toBe(true);
    expect(document.querySelector('details[data-add-after]')).toBeNull();
  });
});
