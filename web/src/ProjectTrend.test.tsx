// @vitest-environment jsdom
import { afterEach, describe, expect, it, onTestFinished } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import example from '../../examples/project-trend.json';
import sectioned from '../../examples/report.json';
import comparisonExample from '../../examples/comparison.json';
import { ReportPanel } from './ReportPanel';
import { ApiError, createApi, type Api } from './api';
import { ProjectTrend, TREND_MAX_RUNS, pointLabel } from './ProjectTrend';
import { formatRoute, parseRoute } from './router';
import { ComparisonSection } from './HistoryView';
import { json, mockFetch } from './test-utils';
import { ko } from './locales/ko';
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
// A flat published report (no analysis sections), the shape of older generators.
const flat = () => {
  const doc = { ...structuredClone(sectioned), demo: false } as Record<string, unknown>;
  for (const k of ['overview', 'environment', 'documents', 'static_analysis', 'metrics', 'secrets', 'code_review', 'gaps']) delete doc[k];
  return doc as typeof sectioned;
};
const show = (api: Api) => render(<ProjectTrend api={api} projectId="p" href={href} compareHref={compareHref} />);
// A chart point's name: its SVG <title> (also its tooltip).
const nameOf = (a: Element) => a.querySelector('title')!.textContent!;

describe('project trend', () => {
  it('reads the example: counted numbers, what was left out, reasons, never a zero for a failed run', async () => {
    const { api, calls } = withTrend(example);
    show(api);
    const table = await screen.findByRole('table');
    expect(calls[0]!.url).toBe('/api/v1/projects/p/trend?limit=20');
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(8);
    const cells = (row: number) => within(rows[row]!).getAllByRole('cell').map(c => c.textContent);
    // A completed pair: counted new (1 of 2), resolved 3, and the left-out entries in words. Three of
    // its action items went on from the run before.
    expect(cells(1).slice(1, 4)).toEqual(['4' + t.carried(3), '1', '3']);
    expect(rows[1]!.textContent).toContain(t.newLeftOut(1));
    expect(rows[1]!.textContent).toContain(t.unverified(1));
    // Compared with a partial baseline: numbers, and the partial side named.
    expect(cells(2).slice(2, 4)).toEqual(['1', '1']);
    expect(rows[2]!.textContent).toContain(t.partialBaseline);
    expect(rows[2]!.textContent).toContain(t.newLeftOut(2));
    // The failed run: its reason, no count; the runs without a baseline say so.
    expect(rows[5]!.textContent).toContain(t.reasons.report_failed);
    expect(rows[4]!.textContent).toContain(t.reasons.no_baseline);
    // One report that can no longer be read: its own point and the one comparing with it say so.
    expect(rows[7]!.textContent).toContain(t.reasons.report_unreadable);
    expect(rows[6]!.textContent).toContain(t.reasons.baseline_unreadable);
    expect(cells(6)[1]).toBe('4');
    // Every chart point is a link: a compared run opens at its comparison, the others at the run.
    const chart = screen.getByRole('group', { name: t.chartLabel });
    const links = within(chart).getAllByRole('link');
    const oldestFirst = [...example.points].reverse();
    expect(links.map(a => a.getAttribute('href'))).toEqual(oldestFirst.map(p => (p.change && p.baseline ? compareHref(p.run_id, p.baseline.run_id) : href(p.run_id))));
    // The link's name is its <title> alone: no aria-label repeating it.
    expect(links.every(a => !a.hasAttribute('aria-label'))).toBe(true);
    expect(within(chart).getByRole('link', { name: pointLabel(oldestFirst[0] as never) })).toBe(links[0]);
    expect(nameOf(links[0]!)).toContain(t.reasons.report_unreadable);
    expect(nameOf(links[0]!)).not.toContain('조치 항목');
    const compared = nameOf(links[6]!);
    expect(compared).toContain('새로 생긴 것 1개 · 해결된 것 3개');
    expect(compared).toContain(t.newLeftOut(1));
    expect(nameOf(links[5]!)).toContain(t.partialBaseline);
    // The drawn labels come from the locale's marks: a limited count is starred.
    expect(within(links[6]!).getByText(t.marks.added(1) + t.marks.limited)).toBeTruthy();
    expect(within(links[6]!).getByText(t.marks.resolved(3))).toBeTruthy();
    // The table's comparison link goes to the same place as the point.
    expect(within(rows[1]!).getByRole('link', { name: /비교 보기/ }).getAttribute('href')).toBe(links[6]!.getAttribute('href'));
    expect(screen.queryByText(t.noneCompared)).toBeNull();
  });

  // TC-644: where a report folded findings of one defect, the trend says so beside its action
  // items and explains once that the count changed there, not the defects.
  it('marks the reports whose action items count folded findings once', async () => {
    const doc = copy();
    const { api } = withTrend(example);
    show(api);
    await screen.findByRole('table');
    expect(document.querySelector('[data-merged-intro]')).toBeNull();
    cleanup();
    const at = doc.points.findIndex((p: { report: { summary: unknown } | null }) => p.report?.summary != null);
    (doc.points[at]!.report as Record<string, unknown>).merged_findings = 2;
    show(withTrend(doc).api);
    const table = await screen.findByRole('table');
    expect(document.querySelector('[data-merged-intro]')?.textContent).toBe(t.mergedIntro);
    const row = within(table).getAllByRole('row')[at + 1]!;
    expect(row.querySelector('[data-merged-findings="2"]')?.textContent).toBe(t.merged(2));
  });

  // TC-1832: a very large value is drawn shortened with its exact number, and the legend says so; a
  // trend without one has no such mark. The longest run's time is written, as its bars have no labels.
  it('marks a value drawn shortened and keeps its number', async () => {
    show(withTrend(example).api);
    await screen.findByRole('table');
    expect(screen.queryByText(t.legend.shortened)).toBeNull();
    expect(document.querySelector('[data-shortened]')).toBeNull();
    cleanup();
    const doc = copy();
    const point = doc.points.find(p => p.report?.summary && p.change)!;
    const values = [11, 6, 10, 14, 412, 9, 13, 8];
    doc.points = values.map((actionable, i) => {
      const p = structuredClone(point);
      p.run_id = `run-${i}`;
      p.report!.summary!.actionable_findings = actionable;
      p.duration_seconds = i === 2 ? 10_700 : 640 + i;
      return p;
    });
    show(withTrend(doc).api);
    await screen.findByRole('table');
    expect(screen.getByText(t.legend.shortened)).toBeTruthy();
    const large = document.querySelector('.trend-point[href*="run-4"]')!;
    expect(large.querySelector('[data-shortened]')).not.toBeNull();
    expect(within(large as unknown as HTMLElement).getByText('412')).toBeTruthy();
    expect(document.querySelector('.trend-point[href*="run-3"] [data-shortened]')).toBeNull();
    expect(screen.getByText(t.panels.duration(ko.runHistory.duration(10_700)))).toBeTruthy();
  });

  // TC-1835: runs analysed the earlier way and runs of the thirteen stages do not count the same
  // things. The chart draws a line where the thirteen stages begin and a sentence names that run.
  it('says from which run on the thirteen stages count, when the window holds both ways', async () => {
    const mixed = (profiles: string[]) => {
      const doc = copy();
      const point = doc.points.find(p => p.report?.summary)!;
      // The newest first, as the server answers.
      doc.points = profiles.map((profile, i) => ({ ...structuredClone(point), run_id: `run-${i}`, profile, created_at: new Date(Date.UTC(2026, 11, 20 - i, 3)).toISOString() }));
      return doc;
    };
    const doc = mixed(['stages', 'stages', 'deep-review', 'stages', 'focused']);
    show(withTrend(doc).api);
    await screen.findByRole('table');
    // The newest run of the earlier way is the third: the thirteen stages alone begin at the second.
    const at = new Date(doc.points[1]!.created_at);
    expect(document.querySelector('[data-basis-change]')!.textContent).toBe(t.basisChange(ko.projects.runCrumb(at, new Date())));
    const line = Number(document.querySelector('[data-basis-line]')!.getAttribute('x1'));
    const hit = (run: string) => Number(document.querySelector(`.trend-point[href$="${run}"] .trend-hit, .trend-point[href*="${run}/"] .trend-hit`)!.getAttribute('x'));
    expect(line).toBeGreaterThan(hit('run-2'));
    expect(line).toBeLessThanOrEqual(hit('run-1'));
    for (const one of [['stages', 'stages'], ['deep-review', 'with-tests'], ['deep-review', 'stages']]) {
      cleanup();
      show(withTrend(mixed(one)).api);
      await screen.findByRole('table');
      expect(document.querySelector('[data-basis-change], [data-basis-line]')).toBeNull();
    }
  });

  // TC-1933: an analysis that went on from the last one also counts what that one left. The chart
  // draws a line where this begins, a sentence names the run and each row says how many they are.
  it('says from which run on the problems of earlier analyses are counted too', async () => {
    const trendOf = (carried: (number | null)[]) => {
      const doc = copy();
      const point = doc.points.find(p => p.report?.summary)!;
      // The newest first, as the server answers; null is a run without numbers.
      doc.points = carried.map((n, i) => ({ ...structuredClone(point), run_id: `run-${i}`, created_at: new Date(Date.UTC(2026, 11, 20 - i, 3)).toISOString(),
        report: { ...structuredClone(point.report!), ...(n === null ? { status: 'failed', summary: null } : {}), carried_findings: n ?? 0 } })) as typeof doc.points;
      return doc;
    };
    const doc = trendOf([4, 0, 3, null, 0, 0]);
    show(withTrend(doc).api);
    const table = await screen.findByRole('table');
    const at = new Date(doc.points[2]!.created_at);
    expect([...document.querySelectorAll('[data-basis-change]')].map(x => x.textContent)).toEqual([t.carriedFrom(ko.projects.runCrumb(at, new Date()))]);
    const lines = document.querySelectorAll('[data-basis-line]');
    const hit = (run: string) => Number(document.querySelector(`.trend-point[href$="${run}"] .trend-hit, .trend-point[href*="${run}/"] .trend-hit`)!.getAttribute('x'));
    expect(lines).toHaveLength(1);
    expect(Number(lines[0]!.getAttribute('x1'))).toBeGreaterThan(hit('run-3'));
    expect(Number(lines[0]!.getAttribute('x1'))).toBeLessThanOrEqual(hit('run-2'));
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows.map(r => r.querySelector('[data-carried-findings]')?.textContent ?? null)).toEqual([t.carried(4), null, t.carried(3), null, null, null]);
    // Nothing older counts otherwise: there is no line to draw.
    for (const one of [[0, 0], [2, 1], [2, null]]) {
      cleanup();
      show(withTrend(trendOf(one)).api);
      await screen.findByRole('table');
      expect(document.querySelector('[data-basis-change], [data-basis-line]')).toBeNull();
    }
    // Both ways of counting can change within the window: each has its line and its sentence.
    cleanup();
    const both = trendOf([2, 0, 0]);
    both.points[2]!.profile = 'deep-review';
    show(withTrend(both).api);
    await screen.findByRole('table');
    expect(document.querySelectorAll('[data-basis-line]')).toHaveLength(2);
    expect([...document.querySelectorAll('[data-basis-change]')].map(x => x.textContent)).toEqual([
      t.basisChange(ko.projects.runCrumb(new Date(both.points[1]!.created_at), new Date())), t.carriedFrom(ko.projects.runCrumb(new Date(both.points[0]!.created_at), new Date()))]);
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

  it('asks for more runs only when the server has more, busy meanwhile, and says when even the most is not all', async () => {
    let answer: () => void = () => {};
    const m = mockFetch(async call => {
      if (call.url.endsWith(`limit=${TREND_MAX_RUNS}`)) await new Promise<void>(resolve => { answer = resolve; });
      return json(200, { ...copy(), more: true, limit: call.url.endsWith(`limit=${TREND_MAX_RUNS}`) ? TREND_MAX_RUNS : 20 });
    });
    show(createApi({ fetch: m.fetch }));
    const more = await screen.findByRole('button', { name: t.showMore(TREND_MAX_RUNS) });
    const section = screen.getByRole('region', { name: t.title });
    expect(section.getAttribute('aria-busy')).toBe('false');
    fireEvent.click(more);
    // The shown trend stays while the larger window is read, and the section says it is busy.
    await waitFor(() => expect(section.getAttribute('aria-busy')).toBe('true'));
    expect(screen.getByRole('table')).toBeTruthy();
    expect(m.calls.map(c => c.url)).toContain(`/api/v1/projects/p/trend?limit=${TREND_MAX_RUNS}`);
    answer();
    await waitFor(() => expect(section.getAttribute('aria-busy')).toBe('false'));
    expect(screen.queryByRole('button', { name: t.showMore(TREND_MAX_RUNS) })).toBeNull();
    expect(screen.getByText(t.olderBeyond(TREND_MAX_RUNS))).toBeTruthy();
  });

  it('shows what the server computed before its deadline and continues on reload', async () => {
    const cut = copy();
    cut.partial = true;
    Object.assign(cut.points[1]!, { comparable: false, not_comparable_reason: 'not_computed_yet', change: null });
    Object.assign(cut.points[2]!, { report: null, baseline: null, comparable: false, not_comparable_reason: 'not_computed_yet', change: null });
    const answers = [cut, example];
    const m = mockFetch(() => json(200, answers.shift()));
    show(createApi({ fetch: m.fetch }));
    const table = await screen.findByRole('table');
    expect(screen.getByText(t.partialAnswer)).toBeTruthy();
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows[1]!.textContent).toContain(t.reasons.not_computed_yet);
    expect(rows[2]!.textContent).toContain(t.reasons.not_computed_yet);
    expect(screen.queryByText(t.noneCompared)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: t.partialReload }));
    await waitFor(() => expect(screen.queryByText(t.partialAnswer)).toBeNull());
    expect(m.calls).toHaveLength(2);
    expect(within(screen.getByRole('table')).getAllByRole('row')[2]!.textContent).not.toContain(t.reasons.not_computed_yet);
  });

  it('makes room for long counts instead of letting them overlap', async () => {
    // Enough runs that the columns are at their narrowest, one of them with four-digit counts.
    const doc = copy();
    const wide = structuredClone(doc.points[1]!);
    Object.assign(wide.change!, { counts: { ...wide.change!.counts, new: 4322, resolved_observed: 1234 }, new: 4321 });
    doc.points = Array.from({ length: 24 }, (_, i) => ({ ...structuredClone(i === 0 ? wide : doc.points[1]!), run_id: `r${i}` }));
    show(withTrend(doc).api);
    const chart = await screen.findByRole('group', { name: t.chartLabel });
    // Every column (its link's hit area) is at least as wide as the widest label, "+4321*".
    const label = t.marks.added(4321) + t.marks.limited;
    expect(within(chart).getByText(label)).toBeTruthy();
    for (const hit of chart.querySelectorAll('.trend-hit')) expect(Number(hit.getAttribute('width'))).toBeGreaterThanOrEqual(label.length * 7);
  });

  it('names the baseline run once in the table', async () => {
    show(withTrend(example).api);
    const table = await screen.findByRole('table');
    const compared = example.points.find(p => p.baseline !== null && example.points.some(q => q.run_id === p.baseline!.run_id))!;
    const link = within(table).getAllByRole('link').find(a => a.getAttribute('href') === href(compared.baseline!.run_id) && a.closest('td'))!;
    expect(link.textContent).toMatch(/ 실행$/);
    expect(link.textContent).not.toMatch(/실행 실행/);
  });

  it('refuses a trend whose numbers and reasons disagree instead of guessing', async () => {
    for (const edit of [
      (d: any) => { d.points[5].report.summary = { total_findings: 0, actionable_findings: 0, pending_candidates: 0, refuted_findings: 0, hidden_findings: 0 }; },
      (d: any) => { d.points[1].not_comparable_reason = 'no_baseline'; },
      (d: any) => { d.points[1].change.new = 2; },
      (d: any) => { d.points[4].change = { counts: { new: 0, persisting: 0, changed: 0, absent_unverified: 0, resolved_observed: 0 }, new: 0, new_left_out: 0 }; },
      (d: any) => { d.points[0].not_comparable_reason = 'no_baseline'; },
      (d: any) => { d.points[7].report = structuredClone(d.points[6].report); },
      (d: any) => { d.points[6].not_comparable_reason = 'not_computed_yet'; },
      (d: any) => { d.partial = true; },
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

  it('opens a published report at its comparison, landing once the comparison is read', async () => {
    const scroll = Element.prototype.scrollIntoView;
    onTestFinished(() => { Element.prototype.scrollIntoView = scroll; });
    const sectionedDoc = { ...structuredClone(sectioned), demo: false };
    for (const doc of [sectionedDoc, flat()]) {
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
      // The fold holding the comparison opens by itself; while the comparison is a placeholder
      // the page does not move to it. The placeholder shows as soon as the report does, and the
      // request for the comparison goes out from an effect after that, so wait for both.
      await waitFor(() => {
        expect(document.querySelector('#report-comparison .skeleton')).not.toBeNull();
        expect(m.calls.some(c => c.url.includes(`/runs/${run}/comparison`))).toBe(true);
      });
      expect(document.activeElement?.id).not.toBe('comparison-title');
      expect(scrolled.some(el => el.id === 'report-comparison')).toBe(false);
      answer();
      // Read: the section scrolls into view and its heading takes the focus.
      await waitFor(() => expect(document.activeElement?.id).toBe('comparison-title'));
      expect(document.querySelector('#report-comparison .skeleton')).toBeNull();
      expect(within(document.getElementById('report-comparison')!).queryByRole('button')).toBeNull();
      expect(scrolled.filter(el => el.id === 'report-comparison')).toHaveLength(1);
      // In a sectioned report the comparison sits in a fold: closing it and opening it again is
      // the reader's doing, and does not move the page or the focus.
      // The sectioned report keeps the comparison in a fold; the flat one shows it directly.
      const fold = document.getElementById('comparison-title')!.closest('details.report-more');
      expect(fold === null).toBe(doc !== sectionedDoc);
      if (fold) {
        const elsewhere = document.body.appendChild(document.createElement('button'));
        const summary = fold!.querySelector(':scope > summary')!;
        fireEvent.click(summary);
        await waitFor(() => expect(document.getElementById('comparison-title')).toBeNull());
        elsewhere.focus();
        fireEvent.click(summary);
        await waitFor(() => expect(document.getElementById('comparison-title')).not.toBeNull());
        await new Promise(resolve => setTimeout(resolve, 20));
        expect(document.activeElement).toBe(elsewhere);
        expect(scrolled.filter(el => el.id === 'report-comparison')).toHaveLength(1);
        elsewhere.remove();
      }
      cleanup();
    }
  });

  it('moves the focus to the comparison heading when the address asks for it, once it is read, and only once', () => {
    const failed = { state: 'failed' as const, error: { message: '실패', detail: null, requestId: null } };
    const view = render(<ComparisonSection load={{ state: 'loading' }} reload={() => {}} land />);
    expect(document.activeElement?.id).not.toBe('comparison-title');
    view.rerender(<ComparisonSection load={failed} reload={() => {}} land />);
    expect(document.activeElement?.id).toBe('comparison-title');
    // A reload later does not take the focus back from where the reader moved it.
    const elsewhere = document.body.appendChild(document.createElement('button'));
    onTestFinished(() => elsewhere.remove());
    elsewhere.focus();
    view.rerender(<ComparisonSection load={{ state: 'loading' }} reload={() => {}} land />);
    view.rerender(<ComparisonSection load={failed} reload={() => {}} land />);
    expect(document.activeElement).toBe(elsewhere);
    cleanup();
    render(<ComparisonSection load={failed} reload={() => {}} />);
    expect(document.activeElement?.id).not.toBe('comparison-title');
  });
});
