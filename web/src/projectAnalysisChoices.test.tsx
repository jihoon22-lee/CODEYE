// @vitest-environment jsdom
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createApi, type Project, type Setup } from './api';
import { ko } from './locales/ko';
import { ProjectSettings } from './ProjectSettings';
import { json, mockFetch, PROJECT } from './test-utils';

afterEach(cleanup);

const q = ko.quick;
const LABELS = { send_source_to_model: q.sendSource, run_build_scripts: q.runBuildScripts, fetch_dependencies: q.fetchDependencies } as const;
type Key = keyof typeof LABELS;

const SETUP: Setup = {
  is_admin: false,
  service_origin: null,
  model: { configured: true, id: 'model', probe: null },
  git: { available: true, hosts: ['github.com'] },
  readable_folders: [],
  analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true }, git: { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true } },
  available: {},
  tools: null,
  github: null,
  offline: false,
};

const box = (key: Key) => screen.getByRole('checkbox', { name: LABELS[key] }) as HTMLInputElement;

// The settings tab as the project screen holds it: a save replaces the project.
function Screen({ initial, api, setup }: { initial: Project; api: ReturnType<typeof createApi>; setup: Setup | null }) {
  const [project, setProject] = useState(initial);
  return <ProjectSettings api={api} project={project} setup={setup} onChanged={setProject} onDeleted={() => {}} onForbidden={() => {}} />;
}

function mount(analysis: Record<string, unknown>, over: Record<string, unknown> = {}, setup: Setup | null = SETUP) {
  const m = mockFetch(call => json(200, { ...PROJECT, ...over, archived_at: null, analysis: { ...analysis, ...(call.body as object) } }));
  const api = createApi({ fetch: m.fetch });
  const project = { ...PROJECT, ...over, analysis, archived_at: null } as unknown as Project;
  render(<Screen initial={project} api={api} setup={setup} />);
  return m;
}

// TC-1620: a project manager turns each analysis choice off and on again in
// the settings tab; every save sends the changed choice alone, and the box
// follows the saved project.
describe('the analysis choices of the settings tab', () => {
  it('turns each choice off and on with the change alone sent', async () => {
    const stored = { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true, comment_on_pull_request: true, inline_comment_limit: 5, ignore_repository_settings: true };
    const m = mount(stored);
    expect(screen.getByText(ko.projectManage.analysisNext)).toBeTruthy();
    for (const key of Object.keys(LABELS) as Key[]) {
      for (const value of [false, true]) {
        const before = m.calls.length;
        expect(box(key).checked).toBe(!value);
        fireEvent.click(box(key));
        await waitFor(() => expect(box(key).checked).toBe(value));
        await waitFor(() => expect(box(key).disabled).toBe(false));
        expect(m.calls.length).toBe(before + 1);
        expect(m.calls.at(-1)).toMatchObject({ method: 'PATCH', url: `/api/v1/projects/${PROJECT.id}/analysis` });
        expect(m.calls.at(-1)!.body).toEqual({ [key]: value });
      }
    }
  });

  // TC-1621: a choice the analysis node or the administrator refuses this
  // user is disabled with the reason registration gives; it is not sent when
  // another choice is saved.
  it('disables a refused choice with its reason and does not send it', async () => {
    const setup: Setup = { ...SETUP, available: {
      build_scripts: { available: false, reason: 'node_disabled' },
      model_review: { available: false, reason: 'not_offered' },
    } };
    const stored = { send_source_to_model: false, run_build_scripts: true, fetch_dependencies: true };
    const m = mount(stored, {}, setup);
    expect(box('run_build_scripts').disabled).toBe(true);
    expect(box('send_source_to_model').disabled).toBe(true);
    expect(box('fetch_dependencies').disabled).toBe(false);
    const reasons = (key: Key) => document.querySelector(`[data-unavailable="${key}"]`)?.textContent;
    expect(reasons('run_build_scripts')).toBe(q.unavailable(q.reasons.node_disabled));
    expect(reasons('send_source_to_model')).toBe(q.unavailable(q.reasons.not_offered));
    expect(reasons('fetch_dependencies')).toBeUndefined();
    expect(box('run_build_scripts').getAttribute('aria-describedby')).toContain('run_build_scripts-reason');
    expect(box('run_build_scripts').checked).toBe(true);
    fireEvent.click(box('run_build_scripts'));
    expect(m.calls).toEqual([]);
    fireEvent.click(box('fetch_dependencies'));
    await waitFor(() => expect(m.calls.length).toBe(1));
    expect(m.calls[0]!.body).toEqual({ fetch_dependencies: false });
  });

  // TC-1622: a member who may not manage the project sees the stored choices
  // with the boxes disabled and saves nothing.
  it('shows a member the stored choices read-only', () => {
    const m = mount({ send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true }, { role: 'viewer', can_run: false, can_manage: false });
    expect([box('send_source_to_model').checked, box('run_build_scripts').checked, box('fetch_dependencies').checked]).toEqual([true, false, true]);
    for (const key of Object.keys(LABELS) as Key[]) expect(box(key).disabled).toBe(true);
    expect(screen.getByText(ko.improve.needsManager)).toBeTruthy();
    expect(screen.queryByText(ko.projectManage.analysisNext)).toBeNull();
    fireEvent.click(box('run_build_scripts'));
    expect(m.calls.map(c => `${c.method} ${c.url}`)).toEqual([]);
  });
});

// TC-1882: two people (or two tabs) have the same project open and change different choices. Nobody's
// change is undone, also not by a screen that still shows the older set, and that screen then shows
// what the service has.
describe('choices changed on two screens', () => {
  const stored = { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true };
  // The service: PUT replaces the whole set, PATCH changes the choices it names.
  function service() {
    let analysis: Record<string, unknown> = { ...stored };
    const m = mockFetch(call => {
      analysis = { ...(call.method === 'PATCH' ? analysis : {}), ...(call.body as object) };
      return json(200, { ...PROJECT, archived_at: null, analysis });
    });
    return { ...m, analysis: () => analysis };
  }
  function open(api: ReturnType<typeof createApi>) {
    const project = { ...PROJECT, analysis: stored, archived_at: null } as unknown as Project;
    const { container } = render(<Screen initial={project} api={api} setup={SETUP} />);
    return { ...within(container), box: (key: Key) => within(container).getByRole('checkbox', { name: LABELS[key] }) as HTMLInputElement };
  }

  it('keeps both changes', async () => {
    const s = service();
    const api = createApi({ fetch: s.fetch });
    const first = open(api), second = open(api);
    fireEvent.click(first.box('run_build_scripts'));
    await waitFor(() => expect(first.box('run_build_scripts').checked).toBe(false));
    expect(second.box('run_build_scripts').checked).toBe(true);
    fireEvent.click(second.box('fetch_dependencies'));
    await waitFor(() => expect(second.box('fetch_dependencies').checked).toBe(false));
    expect(s.analysis()).toEqual({ ...stored, run_build_scripts: false, fetch_dependencies: false });
    expect(second.box('run_build_scripts').checked).toBe(false);
    // The first screen still shows the dependencies on when it turns the repository's settings file off.
    fireEvent.click(first.getByRole('button', { name: ko.projectManage.repositorySettingsIgnore }));
    await first.findByRole('button', { name: ko.projectManage.repositorySettingsApply });
    expect(s.analysis()).toEqual({ ...stored, run_build_scripts: false, fetch_dependencies: false, ignore_repository_settings: true });
  });
});
