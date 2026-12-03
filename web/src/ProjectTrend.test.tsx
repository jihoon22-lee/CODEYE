// @vitest-environment jsdom
import { afterEach, describe, expect, it, onTestFinished } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import example from '../../examples/project-trend.json';
import sectioned from '../../examples/report.json';
import comparisonExample from '../../examples/comparison.json';
import { ReportPanel } from './ReportPanel';
import { ApiError, createApi, type Api } from './api';
import { ProjectTrend, pointLabel } from './ProjectTrend';
import { formatRoute, parseRoute } from './router';
import { ComparisonSection } from './HistoryView';
import { json, mockFetch } from './test-utils';
import { trendKo as t } from './locales/trend-ko';

// TC-473: the trend tab draws only the server's numbers, says what a partial comparison left
// out and why a run has none, and offers the same values as a table and as keyboard-reachable
// links that open the run at its comparison (docs/REPORT.md#프로젝트-추세).

afterEach(cleanup);

const href = (run: string) => `#/projects/p/runs/${run}`;
const compareHref = (run: string, base: string) => `#/projects/p/runs/${run}/compare/${base}/comparison`;
const withTrend = (doc: unknown) => {
  const m = mockFetch(() => json(200, doc));
  return { api: createApi({ fetch: m.fetch }), calls: m.calls };
};
const copy = () => structuredClone(example) as typeof example & Record<string, any>;
// A flat published report (no sections), the shape of older generators.
const flat = () => {
  const { sections: _, ...doc } = structuredClone(sectioned) as typeof sectioned & { sections?: unknown };
  return { ...doc, demo: false } as typeof sectioned;
};
const show = (api: Api) => render(<ProjectTrend api={api} projectId="p" href={href} compareHref={compareHref} />);

describe('project trend', () => {
  it('reads the example: counted numbers, what was left out, reasons, never a zero for a failed run', async () => {
    const { api, calls } = withTrend(example);
    show(api);
    const table = await screen.findByRole('table');
    expect(calls[0]!.url).toBe('/api/v1/projects/p/trend?limit=20');
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(6);
    const cells = (row: number) => within(rows[row]!).getAllByRole('cell').map(c => c.textContent);
    // A completed pair: counted new (1 of 2), resolved 3, and the left-out entries in words.
    expect(cells(1).slice(1, 4)).toEqual(['4', '1', '3']);
    expect(rows[1]!.textContent).toContain(t.newLeftOut(1));
    expect(rows[1]!.textContent).toContain(t.unverified(1));
    // Compared with a partial baseline: numbers, and the partial side named.
    expect(cells(2).slice(2, 4)).toEqual(['1', '1']);
    expect(rows[2]!.textContent).toContain(t.partialBaseline);
    expect(rows[2]!.textContent).toContain(t.newLeftOut(2));
    // The failed run: its reason, no count; the runs without a baseline say so.
    expect(rows[5]!.textContent).toContain(t.reasons.report_failed);
    expect(rows[4]!.textContent).toContain(t.reasons.no_baseline);
    // Every chart point is a link: a compared run opens at its comparison, the others at the run.
    const chart = screen.getByRole('group', { name: t.chartLabel });
    const links = within(chart).getAllByRole('link');
    const oldestFirst = [...example.points].reverse();
    expect(links.map(a => a.getAttribute('href'))).toEqual(oldestFirst.map(p => (p.change && p.baseline ? compareHref(p.run_id, p.baseline.run_id) : href(p.run_id))));
    expect(links[0]!.getAttribute('aria-label')).toBe(pointLabel(oldestFirst[0] as never));
    expect(links[0]!.getAttribute('aria-label')).not.toContain('조치 항목');
    const compared = links[4]!.getAttribute('aria-label')!;
    expect(compared).toContain('새로 생긴 것 1개 · 해결된 것 3개');
    expect(compared).toContain(t.newLeftOut(1));
    expect(links[3]!.getAttribute('aria-label')).toContain(t.partialBaseline);
    // The table's comparison link goes to the same place as the point.
    expect(within(rows[1]!).getByRole('link', { name: /비교 보기/ }).getAttribute('href')).toBe(links[4]!.getAttribute('href'));
    expect(screen.queryByText(t.noneCompared)).toBeNull();
  });

  it('says when there is nothing, one run, or nothing compared yet', async () => {
    show(withTrend({ ...copy(), points: [] }).api);
    expect(await screen.findByText(t.empty)).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
    cleanup();
    show(withTrend({ ...copy(), points: [copy().points[4]] }).api);
    expect(await screen.findByText(t.oneRun)).toBeTruthy();
    cleanup();
    const doc = copy();
    doc.points = doc.points.filter(p => !p.comparable);
    show(withTrend(doc).api);
    expect(await screen.findByText(t.noneCompared)).toBeTruthy();
    expect(screen.getAllByRole('row')).toHaveLength(doc.points.length + 1);
  });

  it('asks for more runs only when the server has more', async () => {
    const m = mockFetch(() => json(200, { ...copy(), more: true }));
    show(createApi({ fetch: m.fetch }));
    fireEvent.click(await screen.findByRole('button', { name: t.showMore }));
    await screen.findByRole('table');
    expect(m.calls.map(c => c.url)).toContain('/api/v1/projects/p/trend?limit=50');
  });

  it('refuses a trend whose numbers and reasons disagree instead of guessing', async () => {
    for (const edit of [
      (d: any) => { d.points[5].report.summary = { total_findings: 0, actionable_findings: 0, pending_candidates: 0, refuted_findings: 0, hidden_findings: 0 }; },
      (d: any) => { d.points[1].not_comparable_reason = 'no_baseline'; },
      (d: any) => { d.points[1].change.new = 2; },
      (d: any) => { d.points[4].change = { counts: { new: 0, persisting: 0, changed: 0, absent_unverified: 0, resolved_observed: 0 }, new: 0, new_left_out: 0 }; },
      (d: any) => { d.points[0].not_comparable_reason = 'no_baseline'; },
    ]) {
      const doc = copy();
      edit(doc);
      const error = await withTrend(doc).api.getProjectTrend('p', 20).then(() => null, (e: unknown) => e);
      expect(error instanceof ApiError && error.kind === 'invalid_response').toBe(true);
    }
  });

  it('gives the comparison its own address, with or without a chosen baseline', () => {
    for (const hash of ['#/projects/p/runs/r/compare/b/comparison', '#/projects/p/runs/r/comparison']) {
      const route = parseRoute(hash);
      expect(route).toMatchObject({ view: 'run', runId: 'r', comparison: true });
      expect(formatRoute(route)).toBe(hash);
    }
    expect(parseRoute('#/projects/p/runs/r/comparison/x')).not.toHaveProperty('comparison');
  });

  it('opens a published report at its comparison, focused through the comparison read', async () => {
    const scroll = Element.prototype.scrollIntoView;
    onTestFinished(() => { Element.prototype.scrollIntoView = scroll; });
    for (const doc of [{ ...structuredClone(sectioned), demo: false }, flat()]) {
      const run = doc.run_id;
      const comparison = { ...structuredClone(comparisonExample), run_id: run, revision: doc.revision };
      let answer: () => void = () => {};
      const read = new Promise<void>(resolve => { answer = resolve; });
      const m = mockFetch(async call => {
        if (!call.url.includes('/comparison')) return json(200, doc);
        await read;
        return json(200, comparison);
      });
      const scrolled: Element[] = [];
      Element.prototype.scrollIntoView = function (this: Element) { scrolled.push(this); };
      render(<ReportPanel api={createApi({ fetch: m.fetch })} runID={run} comparison />);
      // The fold holding the comparison opens by itself and its heading takes the focus while it loads.
      await waitFor(() => expect(document.activeElement?.id).toBe('comparison-title'));
      expect(scrolled.some(el => el.id === 'report-comparison')).toBe(true);
      expect(m.calls.some(c => c.url.includes(`/runs/${run}/comparison`))).toBe(true);
      answer();
      await waitFor(() => expect(document.getElementById('report-comparison')!.querySelector('[aria-busy="true"], .skeleton')).toBeNull());
      // Read, not failed: no retry button in the section.
      expect(within(document.getElementById('report-comparison')!).queryByRole('button')).toBeNull();
      expect(document.activeElement?.id).toBe('comparison-title');
      cleanup();
    }
  });

  it('moves the focus to the comparison heading when the address asks for it, and only then', () => {
    render(<ComparisonSection load={{ state: 'loading' }} reload={() => {}} land />);
    expect(document.activeElement?.id).toBe('comparison-title');
    cleanup();
    render(<ComparisonSection load={{ state: 'loading' }} reload={() => {}} />);
    expect(document.activeElement?.id).not.toBe('comparison-title');
  });
});
