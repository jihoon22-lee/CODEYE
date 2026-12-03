// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import example from '../../examples/project-trend.json';
import { ApiError, createApi, type Api } from './api';
import { ProjectTrend, pointLabel } from './ProjectTrend';
import { json, mockFetch } from './test-utils';
import { trendKo as t } from './locales/trend-ko';

// TC-473: the trend tab draws only the server's numbers, says why a run has none, and offers the
// same values as a table and as keyboard-reachable links (docs/REPORT.md#프로젝트-추세).

afterEach(cleanup);

const href = (run: string) => `#/projects/p/runs/${run}`;
const withTrend = (doc: unknown) => {
  const m = mockFetch(() => json(200, doc));
  return { api: createApi({ fetch: m.fetch }), calls: m.calls };
};
const copy = () => structuredClone(example) as typeof example & Record<string, any>;

describe('project trend', () => {
  it('reads the example: links per run, withheld numbers with their reason, never a zero for a failed run', async () => {
    const { api, calls } = withTrend(example);
    render(<ProjectTrend api={api} projectId="p" href={href} />);
    const table = await screen.findByRole('table');
    expect(calls[0]!.url).toBe('/api/v1/projects/p/trend?limit=20');
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(6);
    // The compared run: its counts and the new entries the baseline could not have seen.
    expect(rows[1]!.textContent).toContain('4');
    expect(rows[1]!.textContent).toContain(t.newWithReason(1));
    // The failed run: its status and reason, no count.
    expect(rows[5]!.textContent).toContain(t.reasons.report_failed);
    expect(rows[5]!.textContent).not.toMatch(/조치 항목 0/);
    // The partial run: its action items marked partial, new/resolved withheld with the reason.
    expect(rows[4]!.textContent).toContain('7');
    expect(rows[4]!.textContent).toContain(t.reasons.report_partial);
    expect(rows[2]!.textContent).toContain(t.reasons.baseline_partial);
    // Every chart point is a link to its run with a label that carries the numbers.
    const chart = screen.getByRole('group', { name: t.chartLabel });
    const links = within(chart).getAllByRole('link');
    expect(links.map(a => a.getAttribute('href'))).toEqual([...example.points].reverse().map(p => href(p.run_id)));
    const failed = example.points[5]!;
    expect(links[0]!.getAttribute('aria-label')).toBe(pointLabel(failed as never));
    expect(links[0]!.getAttribute('aria-label')).not.toContain('조치 항목');
    expect(links[4]!.getAttribute('aria-label')).toContain('새로 생긴 것 2개 · 해결된 것 3개');
    expect(screen.queryByText(t.noneCompared)).toBeNull();
  });

  it('says when there is nothing, one run, or nothing compared yet', async () => {
    const empty = withTrend({ ...copy(), points: [] });
    render(<ProjectTrend api={empty.api} projectId="p" href={href} />);
    expect(await screen.findByText(t.empty)).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
    cleanup();
    const one = withTrend({ ...copy(), points: [copy().points[4]] });
    render(<ProjectTrend api={one.api} projectId="p" href={href} />);
    expect(await screen.findByText(t.oneRun)).toBeTruthy();
    cleanup();
    const doc = copy();
    doc.points = doc.points.filter(p => !p.comparable);
    const none = withTrend(doc);
    render(<ProjectTrend api={none.api} projectId="p" href={href} />);
    expect(await screen.findByText(t.noneCompared)).toBeTruthy();
    expect(screen.getAllByRole('row')).toHaveLength(doc.points.length + 1);
  });

  it('asks for more runs only when the server has more', async () => {
    const m = mockFetch(() => json(200, { ...copy(), more: true }));
    render(<ProjectTrend api={createApi({ fetch: m.fetch })} projectId="p" href={href} />);
    fireEvent.click(await screen.findByRole('button', { name: t.showMore }));
    await screen.findByRole('table');
    expect(m.calls.map(c => c.url)).toContain('/api/v1/projects/p/trend?limit=50');
  });

  it('refuses a trend whose numbers and reasons disagree instead of guessing', async () => {
    for (const edit of [
      (d: any) => { d.points[5].report.summary = { total_findings: 0, actionable_findings: 0, pending_candidates: 0, refuted_findings: 0, hidden_findings: 0 }; },
      (d: any) => { d.points[1].not_comparable_reason = 'baseline_partial'; },
      (d: any) => { d.points[2].change = { counts: { new: 0, persisting: 0, changed: 0, absent_unverified: 0, resolved_observed: 0 }, new_with_reason: 0 }; },
      (d: any) => { d.points[0].not_comparable_reason = 'no_baseline'; },
    ]) {
      const doc = copy();
      edit(doc);
      const api: Api = withTrend(doc).api;
      const error = await api.getProjectTrend('p', 20).then(() => null, (e: unknown) => e);
      expect(error instanceof ApiError && error.kind === 'invalid_response').toBe(true);
    }
  });
});
