import { useEffect, useState } from 'react';
import { LoadError, Skeleton } from './LoadState';
import type { Api, ProjectTrend as Trend, TrendPoint } from './api';
import { describeError, isKnownRunStatus, runStatusLabel, shorten, type ErrorText } from './format';
import { ko } from './locales/ko';
import { trendKo as t } from './locales/trend-ko';
import { HelpLink } from './HelpLink';

// The project trend tab (docs/REPORT.md#프로젝트-추세): one small SVG chart and the same values
// as a table. Every number is the server's; a withheld or unknown value is drawn as a mark with
// its reason, never as zero. Shapes, direction and signs carry the meaning; colour (the shared
// tokens, light and dark) only repeats it.

// The server's window: 20 runs by default, at most TREND_MAX_RUNS (GET /projects/{id}/trend).
const TREND_DEFAULT_RUNS = 20;
export const TREND_MAX_RUNS = 50;

const runName = (iso: string) => ko.projects.runCrumb(new Date(iso), new Date());
const reasonText = (reason: string) => (Object.hasOwn(t.reasons, reason) ? t.reasons[reason]! : t.reasonUnknown(shorten(reason, 40)));
const statusText = (status: string) => `${isKnownRunStatus(status) ? ko.runStatusIcons[status] : ko.runStatusUnknownIcon} ${runStatusLabel(status)}`;
const durationText = (p: TrendPoint) => (p.duration_seconds === null ? null : ko.runHistory.duration(p.duration_seconds));
const actionable = (p: TrendPoint) => p.report?.summary?.actionable_findings ?? null;

// What a compared point left out of its count, in words: a partial side, the new entries the
// baseline could not have seen, the vanished ones whose resolution was not verified.
export function limits(p: TrendPoint): string[] {
  if (!p.change) return [];
  const out: string[] = [];
  if (p.report?.status === 'partial') out.push(t.partialRun);
  if (p.baseline?.status === 'partial') out.push(t.partialBaseline);
  if (p.change.new_left_out > 0) out.push(t.newLeftOut(p.change.new_left_out));
  if (p.change.counts.absent_unverified > 0) out.push(t.unverified(p.change.counts.absent_unverified));
  return out;
}
const limited = (p: TrendPoint) => limits(p).length > 0;

// The words a point's link says: the run, its status and every number it has, with what was left out.
export function pointLabel(p: TrendPoint): string {
  const parts = [runName(p.created_at), runStatusLabel(p.status)];
  const n = actionable(p);
  if (n !== null) parts.push(t.pointActionable(n) + (p.report?.status === 'partial' ? ` (${t.pointPartial})` : ''));
  if (p.change) parts.push(t.pointChange(p.change.new, p.change.counts.resolved_observed), ...limits(p));
  else if (p.not_comparable_reason) parts.push(reasonText(p.not_comparable_reason));
  const d = durationText(p);
  if (d) parts.push(t.pointDuration(d));
  return t.point(parts);
}

// The value labels drawn in a run's column.
const addedLabel = (p: TrendPoint) => (p.change ? t.marks.added(p.change.new) + (limited(p) ? t.marks.limited : '') : '');
const resolvedLabel = (p: TrendPoint) => (p.change ? t.marks.resolved(p.change.counts.resolved_observed) : '');

// Each run gets a column at least COLUMN pixels wide (a touch target), wider when a value label
// needs it, so four-digit counts never overlap and every number stays exact (no rounding). The
// chart scrolls inside its own box rather than shrink below that, so the page never scrolls sideways.
const COLUMN = 32, LEFT = 44, RIGHT = 12, CHAR = 7, PAD = 6;
const A = { top: 22, h: 110 }; // action items; the mark of a run without numbers sits under its axis
const B = { top: 176, h: 76 }; // new (up) and resolved (down) around the middle
const C = { top: 286, h: 44 }; // duration
const LABELS = 350, H = 360;

type Href = (p: TrendPoint) => string;

function TrendChart({ points, href }: { points: TrendPoint[]; href: Href }) {
  // Oldest on the left.
  const ps = [...points].reverse();
  const longest = Math.max(0, ...ps.flatMap(p => [String(actionable(p) ?? ''), addedLabel(p), resolvedLabel(p)].map(s => s.length)));
  const column = Math.max(COLUMN, longest * CHAR + PAD);
  const W = Math.max(720, LEFT + RIGHT + ps.length * column);
  const step = (W - LEFT - RIGHT) / Math.max(ps.length, 1);
  const x = (i: number) => LEFT + step * (i + 0.5);
  const maxA = Math.max(1, ...ps.map(p => actionable(p) ?? 0));
  // The top of the panel leaves room for the value written above the highest point.
  const yA = (v: number) => A.top + A.h - (v / maxA) * (A.h - 16);
  const maxB = Math.max(1, ...ps.flatMap(p => (p.change ? [p.change.new, p.change.counts.resolved_observed] : [])));
  const mid = B.top + B.h / 2;
  const hB = (v: number) => (v / maxB) * (B.h / 2 - 12);
  const maxC = Math.max(1, ...ps.map(p => p.duration_seconds ?? 0));
  const bar = Math.max(4, Math.min(18, step * 0.45));
  const index = new Map(ps.map((p, i) => [p.run_id, i]));
  const every = Math.max(1, Math.ceil(ps.length / 12));
  const muted = { fill: 'var(--text-muted)', fontSize: 11 };
  const value = { fill: 'var(--text)', fontSize: 11, textAnchor: 'middle' as const };
  return <div className="trend-chart-box">
    <svg className="trend-chart" width={W} height={H} viewBox={`0 0 ${W} ${H}`} role="group" aria-label={t.chartLabel}>
      <g aria-hidden="true">
        <text x={LEFT} y={A.top - 8} {...muted} fontWeight={700}>{t.panels.actionable}</text>
        <text x={LEFT - 6} y={yA(maxA) + 4} textAnchor="end" {...muted}>{t.axisMax(maxA)}</text>
        <text x={LEFT - 6} y={A.top + A.h + 4} textAnchor="end" {...muted}>0</text>
        <line x1={LEFT} x2={W - RIGHT} y1={A.top + A.h} y2={A.top + A.h} stroke="var(--border-strong)" />
        <text x={LEFT} y={B.top - 8} {...muted} fontWeight={700}>{t.panels.change}</text>
        <line x1={LEFT} x2={W - RIGHT} y1={mid} y2={mid} stroke="var(--border-strong)" />
        <text x={LEFT} y={C.top - 8} {...muted} fontWeight={700}>{t.panels.duration}</text>
        <line x1={LEFT} x2={W - RIGHT} y1={C.top + C.h} y2={C.top + C.h} stroke="var(--border-strong)" />
        {/* A run is joined to the run it was compared with (same source, profile, scope and pull request). */}
        {ps.map((p, i) => {
          const j = p.baseline ? index.get(p.baseline.run_id) : undefined;
          const a = actionable(p);
          const b = j === undefined ? null : actionable(ps[j]!);
          return j !== undefined && a !== null && b !== null ? <line key={`l${p.run_id}`} x1={x(j)} y1={yA(b)} x2={x(i)} y2={yA(a)} stroke="var(--accent)" strokeWidth={1.5} /> : null;
        })}
      </g>
      {ps.map((p, i) => {
        const a = actionable(p);
        const cx = x(i);
        const d = p.duration_seconds;
        // The <title> is the link's name (SVG) and its tooltip: one text, read once.
        return <a key={p.run_id} href={href(p)} className="trend-point">
          <title>{pointLabel(p)}</title>
          <rect className="trend-hit" x={cx - step / 2 + 1} y={2} width={Math.max(step - 2, 2)} height={LABELS - 10} rx={4} />
          <g aria-hidden="true">
            {a === null ? <text x={cx} y={A.top + A.h + 16} {...value} fontSize={13} fill="var(--text-muted)">{t.marks.noNumbers}</text>
              : p.report?.status === 'partial'
                ? <path d={`M${cx},${yA(a) - 6} L${cx + 6},${yA(a) + 5} L${cx - 6},${yA(a) + 5} Z`} fill="var(--surface)" stroke="var(--warn-line)" strokeWidth={2} />
                : <circle cx={cx} cy={yA(a)} r={5} fill="var(--accent)" />}
            {a !== null && <text x={cx} y={yA(a) - 9} {...value}>{a}</text>}
            {p.change ? <>
              <rect x={cx - bar / 2} y={mid - hB(p.change.new)} width={bar} height={hB(p.change.new)} fill="var(--bad-line)" />
              <text x={cx} y={mid - hB(p.change.new) - 3} {...value}>{addedLabel(p)}</text>
              <rect x={cx - bar / 2} y={mid} width={bar} height={hB(p.change.counts.resolved_observed)} fill="var(--ok-line)" />
              <text x={cx} y={mid + hB(p.change.counts.resolved_observed) + 11} {...value}>{resolvedLabel(p)}</text>
            </> : <text x={cx} y={mid + 4} {...value} fontSize={13} fill="var(--text-muted)">{t.marks.notCompared}</text>}
            {d !== null && <rect x={cx - bar / 2} y={C.top + C.h - (d / maxC) * C.h} width={bar} height={(d / maxC) * C.h} fill="var(--neutral-line)" />}
            {i % every === 0 && <text x={cx} y={LABELS} textAnchor="middle" {...muted}>{t.axisDate(new Date(p.created_at))}</text>}
          </g>
        </a>;
      })}
    </svg>
  </div>;
}

function Legend() {
  const l = t.legend;
  return <ul className="plain trend-legend small">
    {[l.completed, l.partial, l.noNumbers, l.line, l.newBar, l.resolvedBar, l.limited, l.notCompared].map(s => <li key={s}>{s}</li>)}
  </ul>;
}

// The explicit table roles are not redundant here: a .stack table turns into blocks on a narrow
// screen (display: block), which drops the native table semantics in some browsers.
function TrendTable({ points, href, compareHref }: { points: TrendPoint[]; href: Href; compareHref: Href }) {
  const c = t.columns;
  const when = new Map(points.map(p => [p.run_id, p.created_at]));
  return <div className="table stack trend-table"><table role="table">
    <caption>{t.caption}</caption>
    <thead role="rowgroup"><tr role="row">{[c.run, c.status, c.actionable, c.added, c.resolved, c.leftOut, c.duration, c.baseline].map(h => <th key={h} scope="col" role="columnheader">{h}</th>)}</tr></thead>
    <tbody role="rowgroup">{points.map(p => {
      const a = actionable(p);
      const base = p.baseline ? when.get(p.baseline.run_id) : undefined;
      const extra = [p.pull_request !== null ? t.pullRequest(p.pull_request) : null, p.scope === 'paths' ? t.pathsScope : null].filter(Boolean).join(' · ');
      const left = limits(p);
      return <tr role="row" key={p.run_id}>
        <th scope="row" role="rowheader" data-label={c.run}><a href={href(p)}>{runName(p.created_at)}</a>{extra && <><br /><small>{extra}</small></>}</th>
        <td role="cell" data-label={c.status}>{statusText(p.status)}</td>
        <td role="cell" data-label={c.actionable}>{a === null ? (p.report ? reasonText(p.not_comparable_reason ?? '') : t.noValue) : <>{a}{p.report?.status === 'partial' && <> <small>({t.pointPartial})</small></>}
          {(p.report?.merged_findings ?? 0) > 0 && <><br /><small data-merged-findings={p.report!.merged_findings}>{t.merged(p.report!.merged_findings)}</small></>}</>}</td>
        {p.change ? <>
          <td role="cell" data-label={c.added}>{p.change.new}</td>
          <td role="cell" data-label={c.resolved}>{p.change.counts.resolved_observed}</td>
          <td role="cell" data-label={c.leftOut}>{left.length === 0 ? t.none : <ul className="plain small">{left.map(s => <li key={s}>{s}</li>)}</ul>}</td>
        </> : <td role="cell" data-label={c.added} colSpan={3}>{t.withheld}: {reasonText(p.not_comparable_reason ?? '')}</td>}
        <td role="cell" data-label={c.duration}>{durationText(p) ?? t.noValue}</td>
        <td role="cell" data-label={c.baseline}>{p.baseline === null ? t.noValue : <>
          <a href={href({ ...p, run_id: p.baseline.run_id })}>{base ? runName(base) : t.baselineOutside}</a>
          {p.change && <><br /><a href={compareHref(p)} aria-label={t.openComparisonOf(runName(p.created_at))}>{t.openComparison}</a></>}
        </>}</td>
      </tr>;
    })}</tbody>
  </table></div>;
}

type Load = { state: 'loading' } | { state: 'failed'; error: ErrorText } | { state: 'ready'; trend: Trend };

// href: a run's screen; compareHref: a run's screen opened at its comparison with this baseline.
export function ProjectTrend({ api, projectId, href, compareHref }: {
  api: Api; projectId: string; href: (runId: string) => string; compareHref: (runId: string, baseline: string) => string;
}) {
  const [limit, setLimit] = useState(TREND_DEFAULT_RUNS);
  const [reloads, setReloads] = useState(0);
  const [load, setLoad] = useState<Load>({ state: 'loading' });
  // A request is out: the first one, "show more" or a reload (the shown trend stays meanwhile).
  const [busy, setBusy] = useState(true);
  useEffect(() => {
    const controller = new AbortController();
    setBusy(true);
    setLoad(l => (l.state === 'ready' ? l : { state: 'loading' }));
    api.getProjectTrend(projectId, limit, controller.signal).then(
      trend => { setLoad({ state: 'ready', trend }); setBusy(false); },
      e => { if (!controller.signal.aborted) { setLoad({ state: 'failed', error: describeError(e) }); setBusy(false); } },
    );
    return () => controller.abort();
  }, [api, projectId, limit, reloads]);
  const points = load.state === 'ready' ? load.trend.points : [];
  const run: Href = p => href(p.run_id);
  // A compared point opens its run at the comparison: what was new and what was resolved.
  const point: Href = p => (p.change && p.baseline ? compareHref(p.run_id, p.baseline.run_id) : href(p.run_id));
  const reload = () => setReloads(n => n + 1);
  const trend = load.state === 'ready' ? load.trend : null;
  return <section className="panel project-trend" aria-labelledby="trend-title" aria-busy={busy}>
    {/* How the trend counts (published values, a changing baseline, partial runs) is in the guide. */}
    <div className="page-head"><h2 id="trend-title">{t.title}</h2><HelpLink href={ko.help.trend} /></div>
    {points.some(p => (p.report?.merged_findings ?? 0) > 0) && <p className="small" data-merged-intro>{t.mergedIntro}</p>}
    {load.state === 'failed' && <LoadError error={load.error} prefix={t.loadFailed} onRetry={reload} retryLabel={t.reload} />}
    <div aria-live="polite">
      {load.state === 'loading' ? <Skeleton label={t.loading} live={false} shape="block" />
        : load.state === 'ready' && points.length === 0 ? <p className="small">{t.empty}</p>
        : load.state === 'ready' && points.length === 1 ? <p className="small">{t.oneRun}</p>
        : load.state === 'ready' && !points.some(p => p.comparable) && !load.trend.partial ? <p className="small" role="note">{t.noneCompared}</p> : null}
      {trend?.partial && <div className="actions" role="note">
        <p className="small">{t.partialAnswer}</p>
        <button type="button" onClick={reload} disabled={busy}>{t.partialReload}</button>
      </div>}
    </div>
    {points.length > 0 && <>
      <p className="small">{t.window(points.length)}</p>
      <TrendChart points={points} href={point} />
      <Legend />
      <TrendTable points={points} href={run} compareHref={point} />
      {trend?.more && (limit < TREND_MAX_RUNS
        ? <div className="actions"><button type="button" onClick={() => setLimit(TREND_MAX_RUNS)} disabled={busy}>{t.showMore(TREND_MAX_RUNS)}</button></div>
        : <p className="small">{t.olderBeyond(TREND_MAX_RUNS)}</p>)}
    </>}
  </section>;
}
