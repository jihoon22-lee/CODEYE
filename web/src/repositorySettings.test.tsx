// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import prReport from '../../examples/report-pull-request.json';
import settingsReport from '../../internal/report/testdata/report-repository-settings.json';
import { parseAnalysisReport } from './analysisReport';
import { createApi, type Project } from './api';
import { ko } from './locales/ko';
import { reportKo as t } from './locales/report-ko';
import { ProjectSettings } from './ProjectSettings';
import { explainReason } from './ReportParts';
import { RepositorySettingsNote } from './ReportSections';
import { json, mockFetch, PROJECT } from './test-utils';

afterEach(cleanup);

type Doc = Record<string, any>;
const applied = {
  state: 'applied', path: '.codeye.yml', source: 'base', base_sha: 'a'.repeat(40), sha256: 'c'.repeat(64), head_sha256: 'd'.repeat(64), pull_request_change: 'changed',
  exclude: [{ pattern: 'gen/**', files: 3, observations: 2 }], include: { paths: ['services/api'], outside_files: 4, observations: 1 },
  disable_rules: [{ analyzer: 'python.ruff', rule: 'E501', observations: 5 }],
  rejected: [{ entry: 'disable_rules', analyzer: 'secrets.gitleaks', index: 0, value: 'generic-api-key', reason: 'secrets_not_disableable' }],
  ignored_files: ['sub/.codeye.yml'], excluded_files: 7, suppressed_observations: 8, suppressed_findings: 6,
};
const withSettings = (s: unknown, version = '34'): Doc => ({ ...structuredClone(prReport), builder: { ...(prReport as Doc).builder, version }, repository_settings: s });

// TC-774: the report screen states what the settings file did — the file's
// digest and source, each exclusion, the include, each disabled rule with
// what it removed, the refused entries with their reasons, the ignored
// files, that excluded files were not analysed and that a pull request
// changes the file — and refuses a section whose counts do not add up or
// that an earlier builder could not have written.
describe('repository settings in the report', () => {
  it('parses and shows the applied settings', () => {
    const doc = withSettings(applied);
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.repositorySettings?.excludedFiles).toBe(7);
    render(<RepositorySettingsNote settings={report.repositorySettings!} />);
    const note = document.querySelector('[data-settings-state="applied"]')!;
    const text = note.textContent ?? '';
    for (const want of ['gen/**', 'services/api', 'python.ruff', 'E501', 'sub/.codeye.yml', t.repositorySettings.excludedNotClean, t.repositorySettings.prChanged,
      t.repositorySettings.reasons.secrets_not_disableable, t.repositorySettings.secretsExempt, 'cccccccccccc']) {
      expect(text).toContain(want);
    }
  });
  it('names why a file is missing, refused or ignored', () => {
    for (const [state, extra, want] of [
      ['absent', {}, t.repositorySettings.absent],
      ['rejected', { reason: 'unsupported_syntax' }, t.repositorySettings.reasons.unsupported_syntax],
      ['ignored_by_project', { sha256: 'e'.repeat(64) }, 'eeeeeeeeeeee'],
      ['ignored_by_project', { source: 'base', base_sha: 'b'.repeat(40), pull_request_change: 'unknown' }, t.repositorySettings.ignoredUnread],
      ['unavailable', { source: 'base', base_sha: 'b'.repeat(40), pull_request_change: 'unknown', reason: 'base_unavailable' }, t.repositorySettings.reasons.base_unavailable],
    ] as const) {
      const doc = withSettings({ state, path: '.codeye.yml', exclude: [], disable_rules: [], rejected: [], ignored_files: [], excluded_files: 0, suppressed_observations: 0, suppressed_findings: 0, ...extra });
      const report = parseAnalysisReport(doc, doc.run_id);
      render(<RepositorySettingsNote settings={report.repositorySettings!} />);
      expect(document.querySelector(`[data-settings-state="${state}"]`)?.textContent).toContain(want);
      cleanup();
    }
  });
  it('shows the report the builder made from records under applied settings', () => {
    const doc = { ...structuredClone(settingsReport), demo: false } as Doc;
    const report = parseAnalysisReport(doc, doc.run_id);
    const s = report.repositorySettings!;
    expect([s.state, s.source, s.excludedFiles]).toEqual(['applied', 'base', 2]);
    render(<RepositorySettingsNote settings={s} />);
    const text = document.querySelector('[data-settings-state="applied"]')?.textContent ?? '';
    for (const want of ['docs/', 'svc/b/charge.go', 'any.lizard', 'cyclomatic_complexity', 'notify', t.repositorySettings.excludedNotClean]) {
      expect(text).toContain(want);
    }
    const item = (doc.documents.items as Doc[]).find(x => x.path === 'docs/design.md')!;
    expect([item.status, item.reason]).toEqual(['excluded', 'repository_settings']);
    expect(explainReason('repository_settings')).not.toBe('repository_settings');
  });
  // TC-1777: a module no analyzer was planned for is named with its language.
  it('names the modules the settings left out as a whole', () => {
    const built = { ...structuredClone(settingsReport), demo: false } as Doc;
    const names = (doc: Doc) => {
      render(<RepositorySettingsNote settings={parseAnalysisReport(doc, doc.run_id).repositorySettings!} />);
      const text = document.querySelector('[data-settings-state="applied"]')?.textContent ?? '';
      cleanup();
      return text;
    };
    expect(names(built)).toMatch(/제외 설정으로 분석하지 않은 모듈.*Go.*svc\/b/);
    expect(names(withSettings({ ...applied, excluded_modules: [{ ecosystem: 'cpp', path: '.' }] }))).toMatch(/C \/ C\+\+.*저장소 루트/);
    expect(names(withSettings(applied))).not.toContain(t.repositorySettings.excludedModules);
    const bad = withSettings({ ...applied, exclude: [], excluded_files: 4, suppressed_observations: 6, excluded_modules: [{ ecosystem: 'go', path: 'gen' }] });
    expect(() => parseAnalysisReport(bad, bad.run_id)).toThrow();
  });
  it('refuses inconsistent sections and does not show one under an earlier builder', () => {
    const doc = withSettings({ ...applied, excluded_files: 6 });
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow();
    const early = withSettings(applied, '33');
    expect(parseAnalysisReport(early, early.run_id).repositorySettings).toBeUndefined();
  });
});

// TC-775: a manager switches the repository settings off and on for the
// project; the whole choice set is sent with the switch.
describe('the ignore switch', () => {
  it('sends the choices with ignore_repository_settings', async () => {
    const analysis = { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true };
    const m = mockFetch(call => json(200, { ...PROJECT, analysis: { ...analysis, ...(call.body as object) } }));
    const api = createApi({ fetch: m.fetch });
    let changed: Project | null = null;
    const project = { ...PROJECT, analysis, archived_at: null } as unknown as Project;
    render(<ProjectSettings api={api} project={project} onChanged={p => { changed = p; }} onDeleted={() => {}} onForbidden={() => {}} />);
    expect(screen.getByRole('status').textContent).toBe(ko.projectManage.repositorySettingsApplied);
    fireEvent.click(screen.getByRole('button', { name: ko.projectManage.repositorySettingsIgnore }));
    await screen.findByRole('button', { name: ko.projectManage.repositorySettingsIgnore });
    await new Promise(r => setTimeout(r, 0));
    const put = m.calls.find(c => c.method === 'PUT')!;
    expect(put.url).toContain('/analysis');
    expect(put.body).toEqual({ ...analysis, ignore_repository_settings: true });
    expect(changed!.analysis?.ignore_repository_settings).toBe(true);
  });
});
