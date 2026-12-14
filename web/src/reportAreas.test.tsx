// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import pullRequest from '../../examples/report-pull-request.json';
import { AREAS, aiReviewRan, parseAnalysisReport, type AnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { actionPlan } from './reportActions';
import { areaLine, readingSummary } from './reportGroups';
import { reportKo as t } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { codeLabels } from './locales/codeLabels';

afterEach(cleanup);

type Doc = Record<string, any>;
const docs: Record<string, Doc> = { 'report.json': sectioned, 'report-pull-request.json': pullRequest };
function parsed(name: string): AnalysisReport {
  const doc = structuredClone(docs[name]);
  doc.demo = false;
  doc.project = { name: 'Billing gateway', source: 'fixtures/modules/input' };
  return parseAnalysisReport(doc, doc.run_id);
}

const sectionOf = { static_analysis: 'static_analysis', structure: 'metrics', duplication: 'metrics', secrets: 'secrets', code_review: 'code_review' } as const;

// TC-1259, TC-1258, TC-1260: the tile beside the title, the navigation, the results table and the
// section's first line show one number per area, the stored one (summary.areas). An AI review that
// did not run is a dash and one line; the gap count is the stored one everywhere.
describe('one number per area', () => {
  it.each(Object.keys(docs))('%s', name => {
    const report = parsed(name);
    const areas = report.areas!;
    const ran = aiReviewRan(report);
    const shown = (area: typeof AREAS[number]) => area === 'code_review' && !ran ? '—' : String(areas[area]);
    const { container } = render(<ReportDocument report={report} />);
    const rows = readingSummary(report);
    const tab = (key: string) => screen.getByRole('tab', { name: t.sections.titles[key as keyof typeof t.sections.titles] });
    const rail = (key: string) => tab(key).querySelector('.report-rail-count')?.textContent;
    // Only the open tab draws its section.
    const open = (key: string) => { fireEvent.click(tab(key)); return container.querySelector('#report-section-' + key)!; };
    for (const area of AREAS) {
      expect(container.querySelector(`[data-area="${area}"]`)!.textContent, area).toBe(shown(area));
      const noScan = area === 'secrets' && report.sections!.secrets.tasks.length === 0;
      if (!noScan) expect(rows.find(row => row.label === codeLabels.areas[area])?.count, area).toBe(shown(area));
      if (sectionOf[area] !== 'metrics') expect(rail(sectionOf[area]), area).toBe(shown(area));
      const line = open(sectionOf[area]).querySelector('[data-area-line], [data-ai-not-run]');
      if (area === 'code_review' && !ran) expect(line?.textContent).toBe(t.reading.aiNotRun);
      else if (sectionOf[area] !== 'metrics') expect(line?.textContent, area).toBe(areaLine(areas, area));
    }
    expect(rail('metrics')).toBe(areas.structure + ' · ' + areas.duplication);
    expect(open('metrics').querySelector('[data-area-line]')!.textContent)
      .toBe(t.reading.metricsAreas(areaLine(areas, 'structure'), areaLine(areas, 'duplication')));
    // The gaps: the stored count; the gaps that only say the AI review did not run fold apart.
    fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));
    expect(container.querySelector('.kf-gaps dd')!.textContent).toBe(String(areas.gaps));
    if (areas.gaps > 0) {
      expect(rail('gaps')).toBe(String(areas.gaps));
      expect(rows.find(row => row.section === 'gaps')?.count).toBe(String(areas.gaps));
    }
    const aiOnly = open('gaps').querySelector('[data-gaps-ai-only]');
    expect(aiOnly !== null).toBe(!ran && report.sections!.gaps.length > areas.gaps);
  });
});

// TC-1257: a graded opening lists the default list's most severe results of every area; a tool
// result carries the word "도구", no AI judgement and no template sentences, and an opening without
// an AI review has no diagnostics fold.
describe('the graded opening', () => {
  it('lists tool results beside the AI items and says no more of the AI review than its tile', () => {
    const report = parsed('report.json');
    const plan = actionPlan(report, report.sections!);
    const ai = new Set(report.sections!.codeReview.findings);
    const { container } = render(<ReportDocument report={report} />);
    const actions = container.querySelector('.report-actions')!;
    expect(actions.querySelector('.report-actions-lead')!.textContent).toBe(a.leadFirst(plan.actions.length));
    const tools = plan.actions.filter(f => !ai.has(f.id));
    expect(tools.length).toBeGreaterThan(0);
    for (const f of tools) {
      const card = actions.querySelector(`[data-finding-card="${f.id}"]`)!;
      expect(card.querySelector('[data-producer="tool"]')!.textContent).toBe(t.keyFacts.producerTool);
      expect(card.textContent).not.toContain(a.recommendation);
    }
    cleanup();
    const off = parsed('report-pull-request.json');
    const { container: other } = render(<ReportDocument report={off} />);
    expect(other.querySelector('#report-tool-diagnostics')).toBeNull();
    expect(other.querySelector('.report-actions')!.textContent).not.toContain(a.openingModel.not_performed);
  });
});

// TC-1261: a graded secrets section lists the detections of its default list and folds the
// reference ones by reason.
describe('the graded secrets section', () => {
  it('folds a detection in test code under its reason', () => {
    const report = parsed('report.json');
    const sc = report.sections!.secrets;
    const first = sc.detections[0];
    const observation = report.observations.find(o => o.id === first.observation)!;
    report.observations.push({ ...observation, id: 'obs_secret_in_tests', reference: 'test_or_example_code' });
    sc.detections.push({ ...first, observation: 'obs_secret_in_tests', place: 'svc/b/charge_test.go:6-6' });
    const { container } = render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.secrets }));
    const section = container.querySelector('#report-section-secrets')!;
    const fold = section.querySelector('[data-reference="test_or_example_code"]')!;
    expect(fold.querySelector('summary')!.textContent).toBe(codeLabels.reference.test_or_example_code + ' 1건');
    expect(fold.textContent).toContain('svc/b/charge_test.go:6-6');
    expect([...section.querySelectorAll('table')].filter(table => !fold.contains(table)).some(table => table.textContent?.includes('svc/b/charge_test.go'))).toBe(false);
  });
});
