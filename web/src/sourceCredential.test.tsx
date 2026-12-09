// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import report from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { parseRun } from './api';
import { reportKo as t } from './locales/report-ko';
import { ReportIdentity } from './ReportParts';
import { runView } from './test-utils';

afterEach(cleanup);

const withCredential = (edit: (inputs: Record<string, unknown>) => void) => {
  const doc = structuredClone(report) as unknown as { run_id: string; demo: boolean; inputs: Record<string, unknown> };
  doc.demo = false;
  edit(doc.inputs);
  return doc;
};

// TC-1014: the credential kind and host of a Git snapshot's fetch, in the run view and the report.
describe('source credential', () => {
  it('reads the run view field and leaves it out when absent', () => {
    expect(parseRun({ ...runView(), source_credential: { kind: 'personal', host: 'github.com' } }).source_credential).toEqual({ kind: 'personal', host: 'github.com' });
    expect(parseRun({ ...runView(), source_credential: null }).source_credential).toBeUndefined();
    expect(() => parseRun({ ...runView(), source_credential: { kind: 'personal' } })).toThrow();
  });

  it('shows the report credential kind and host, only on a Git source', () => {
    const doc = withCredential(i => { i.source_kind = 'git'; i.commit_sha = 'c'.repeat(40); i.source_credential = { kind: 'personal', host: 'github.com' }; });
    const parsed = parseAnalysisReport(doc, doc.run_id);
    expect(parsed.sourceCredential).toEqual({ kind: 'personal', host: 'github.com' });
    render(<ReportIdentity report={parsed} />);
    expect(screen.getByText(`${t.sourceCredentials.personal} · github.com`)).toBeTruthy();
    const local = withCredential(i => { i.source_credential = { kind: 'personal', host: 'github.com' }; });
    expect(() => parseAnalysisReport(local, local.run_id)).toThrow();
    cleanup();
    const remote = withCredential(i => { i.source_kind = 'git'; i.commit_sha = 'c'.repeat(40); i.source_credential = { kind: 'unknown', host: 'github.com' }; });
    render(<ReportIdentity report={parseAnalysisReport(remote, remote.run_id)} />);
    expect(screen.getByText(`${t.sourceCredentials.unknown} · github.com`)).toBeTruthy();
    const plain = withCredential(() => {});
    expect(parseAnalysisReport(plain, plain.run_id).sourceCredential).toBeUndefined();
  });
});
