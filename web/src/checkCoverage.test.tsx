// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import withSlices from '../../examples/report-slices.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { analysisCoverage, checkCoverage, noneText } from './checkCoverage';
import { reportKo as t } from './locales/report-ko';

afterEach(cleanup);

const ok = { status: 'succeeded', accepted: true };
const o = (status: string) => ({ status, accepted: true });

// A "none found" sentence follows how far its check ran (TC-1398).
describe('check coverage', () => {
  it('reads every task completed, some, and the state when none completed', () => {
    expect(checkCoverage([ok, ok])).toBe('all');
    expect(checkCoverage([ok, o('failed')])).toBe('some');
    expect(checkCoverage([])).toBe('not_run');
    expect(checkCoverage([o('unsupported'), o('failed')])).toBe('failed');
    expect(checkCoverage([{ status: 'succeeded', accepted: false }])).toBe('failed');
    expect(checkCoverage([o('cancelled')])).toBe('cancelled');
    expect(checkCoverage([o('skipped_policy'), o('unsupported')])).toBe('unsupported');
    expect(checkCoverage([o('skipped_policy')])).toBe('not_run');
    expect(checkCoverage([o('running'), o('failed')])).toBe('running');
  });

  it('words the sentence as is, of the checked part, or as the state', () => {
    expect(noneText('all', t.sections.noSecrets, t.sections.noSecretsPartial)).toBe('찾은 비밀정보가 없습니다.');
    expect(noneText('some', t.sections.noSecrets, t.sections.noSecretsPartial)).toBe('검사한 범위에서 찾은 비밀정보가 없습니다.');
    expect(noneText('failed', t.sections.noSecrets, t.sections.noSecretsPartial)).toBe('검사하지 못했습니다.');
    expect(noneText('unsupported', t.sections.noSecrets, t.sections.noSecretsPartial)).toBe('이 검사는 지원하지 않습니다.');
    expect(noneText('not_run', t.sections.noSecrets, t.sections.noSecretsPartial)).toBe('검사하지 않았습니다.');
  });

  it('counts the AI review into the whole analysis', () => {
    const sections = (status: string) => ({ staticAnalysis: { stage: { state: '', tasks: 1, succeeded: 0 }, languages: [{ ecosystem: 'go', tools: [{ status, result: 'accepted' }] }] } }) as never;
    expect(analysisCoverage('performed', sections('succeeded'))).toBe('all');
    expect(analysisCoverage('partial', sections('succeeded'))).toBe('some');
    expect(analysisCoverage('not_requested', sections('succeeded'))).toBe('all');
    expect(analysisCoverage('not_requested', sections('failed'))).toBe('failed');
    expect(analysisCoverage('performed', sections('failed'))).toBe('some');
    expect(analysisCoverage('not_performed', sections('succeeded'))).toBe('some');
  });
});

// The secrets section's empty table says a clean scan only when every scan task completed.
describe('secrets empty state', () => {
  for (const [name, statuses, want] of [
    ['every scan task completed', ['succeeded'], '찾은 비밀정보가 없습니다.'],
    ['some scan tasks completed', ['succeeded', 'failed'], '검사한 범위에서 찾은 비밀정보가 없습니다.'],
    ['no scan task completed', ['failed'], '검사하지 못했습니다.'],
  ] as const) {
    it(name, () => {
      const doc = structuredClone(withSlices) as Record<string, any>;
      doc.demo = false;
      delete doc.project;
      doc.secrets.detections = [];
      doc.secrets.withheld_detections = [];
      doc.observations = doc.observations.filter((x: { kind?: string; task_key: string }) => x.task_key !== 'gitleaks');
      const keys: string[] = [];
      statuses.forEach((status, i) => {
        const key = i === 0 ? 'gitleaks' : 'gitleaks.extra';
        keys.push(key);
        if (i > 0) doc.tasks.push({ ...doc.tasks.find((x: { key: string }) => x.key === 'gitleaks'), id: 'extra', key, status });
        for (const lang of doc.static_analysis.languages) for (const tool of lang.tools) if (tool.task_key === key) tool.task_status = status;
      });
      doc.secrets.task_keys = keys;
      const report = parseAnalysisReport(doc, doc.run_id);
      const { container } = render(<ReportDocument report={report} />);
      const text = container.textContent ?? '';
      expect(text).toContain(want);
      if (want !== '찾은 비밀정보가 없습니다.') expect(text.replaceAll('검사한 범위에서 찾은 비밀정보가 없습니다.', '')).not.toContain('찾은 비밀정보가 없습니다.');
    });
  }
});
