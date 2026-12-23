import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { LoadError, Skeleton } from './LoadState';
import type { Api, ProjectTrend as Trend, TrendPoint } from './api';
import { describeError, isKnownRunStatus, runStatusLabel, shorten, type ErrorText } from './format';
import { ko } from './locales/ko';
import { trendKo as t } from './locales/trend-ko';
import { HelpLink } from './HelpLink';
import { markMore } from './scrollStrip';
import { trendScale, type TrendScale } from './trendScale';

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
const carried = (p: TrendPoint) => p.report?.carried_findings ?? 0;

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

// The first run after the last one analysed the earlier way (points: newest first); from it on
// every run is of the thirteen stages. Null when the window holds only one of the two, or an
// earlier-way run is the newest.
function stagesFrom(points: TrendPoint[]): TrendPoint | null {
  const last = points.findIndex(p => p.profile !== 'stages');
  return last > 0 ? points[last - 1]! : null;
}

// The first run whose action items hold problems an earlier analysis found (points: newest first).
// Null when no older run of the window has numbers to read otherwise.
function carriedFrom(points: TrendPoint[]): TrendPoint | null {
  const first = points.map(p => carried(p) > 0).lastIndexOf(true);
  return first >= 0 && points.slice(first + 1).some(p => actionable(p) !== null) ? points[first]! : null;
}

// Where the numbers begin to count other things, with the sentence that says so.
const basisChanges = (points: TrendPoint[]) => [[stagesFrom(points), t.basisChange] as const, [carriedFrom(points), t.carriedFrom] as const]
  .flatMap(([from, says]) => from ? [{ run: from.run_id, text: says(runName(from.created_at)) }] : []);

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
// runs scroll beside the axis rather than shrink below that, so the page never scrolls sideways.
const COLUMN = 32, LEFT = 44, RIGHT = 12, CHAR = 7, PAD = 6;
// The chart's width where the screen has the room.
const WIDTH = 720;
const A = { top: 22, h: 110 }; // action items; the mark of a run without numbers sits under its axis
const B = { top: 176, h: 76 }; // new (up) and resolved (down) around the middle
const C = { top: 286, h: 44 }; // duration
const LABELS = 350, H = 360;

type Href = (p: TrendPoint) => string;

// What the chart draws: each panel's numbers and the heights they get (trendScale.ts).
const counted = (p: TrendPoint) => (p.change ? [p.change.new, p.change.counts.resolved_observed] : []);
function scalesOf(points: TrendPoint[]) {
  return {
    a: trendScale(points.map(p => actionable(p) ?? 0)),
    b: trendScale(points.flatMap(counted)),
    c: trendScale(points.map(p => p.duration_seconds ?? 0)),
  };
}

// The runs' scroller opens at the latest run, on the right, and keeps its distance from that end
// when older runs are added or the width changes. It tells how wide it is, so the runs fill it.
function useLatestInView(runs: number) {
  const ref = useRef<HTMLDivElement>(null);
  const fromEnd = useRef(0);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current!;
    const measure = () => setWidth(el.clientWidth);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const sizes = new ResizeObserver(measure);
    sizes.observe(el);
    return () => sizes.disconnect();
  }, []);
  useLayoutEffect(() => {
    const el = ref.current!;
    el.scrollLeft = el.scrollWidth - el.clientWidth - fromEnd.current;
    return markMore(el);
  }, [runs, width]);
  const onScroll = () => { const el = ref.current!; fromEnd.current = Math.max(0, el.scrollWidth - el.clientWidth - el.scrollLeft); };
  return { ref, width, onScroll };
}

// A bar from its panel's base line, up or down; a shortened one has a gap where the axis breaks.
function Bar({ x, base, width, room, value, scale, down = false, fill }: { x: number; base: number; width: number; room: number; value: number; scale: TrendScale; down?: boolean; fill: string }) {
  const at = (from: number, to: number) => ({ y: down ? base + from : base - to, height: Math.max(to - from, 0) });
  const h = scale.share(value) * room;
  if (scale.cut === null || value <= scale.cut) return <rect x={x} width={width} {...at(0, h)} fill={fill} />;
  const gap = scale.at * room;
  return <g data-shortened=""><rect x={x} width={width} {...at(0, gap - 1.5)} fill={fill} /><rect x={x} width={width} {...at(gap + 1.5, h)} fill={fill} /></g>;
}

function TrendChart({ points, href }: { points: TrendPoint[]; href: Href }) {
  // Oldest on the left.
  const ps = [...points].reverse();
  const longest = Math.max(0, ...ps.flatMap(p => [String(actionable(p) ?? ''), addedLabel(p), resolvedLabel(p)].map(s => s.length)));
  const column = Math.max(COLUMN, longest * CHAR + PAD);
  const { ref, width, onScroll } = useLatestInView(ps.length);
  const W = Math.max(width > 0 ? Math.min(WIDTH, LEFT + width) : WIDTH, LEFT + RIGHT + ps.length * column);
  const step = (W - LEFT - RIGHT) / Math.max(ps.length, 1);
  const x = (i: number) => LEFT + step * (i + 0.5);
  const { a: scaleA, b: scaleB, c: scaleC } = scalesOf(ps);
  // The top of the panel leaves room for the value written above the highest point.
  const atA = (share: number) => A.top + A.h - share * (A.h - 16);
  const yA = (v: number) => atA(scaleA.share(v));
  const mid = B.top + B.h / 2, roomB = B.h / 2 - 12;
  const hB = (v: number) => scaleB.share(v) * roomB;
  const bar = Math.max(4, Math.min(18, step * 0.45));
  const index = new Map(ps.map((p, i) => [p.run_id, i]));
  const every = Math.max(1, Math.ceil(ps.length / 12));
  const muted = { fill: 'var(--text-muted)', fontSize: 11 };
  const value = { fill: 'var(--text)', fontSize: 11, textAnchor: 'middle' as const };
  return <div className="trend-chart-box">
    <svg className="trend-axis" width={LEFT} height={H} aria-hidden="true">
      <text x={LEFT} y={A.top - 8} {...muted} fontWeight={700}>{t.panels.actionable}</text>
      {scaleA.max > 0 && <text x={LEFT - 6} y={yA(scaleA.max) + 4} textAnchor="end" {...muted}>{t.axisMax(scaleA.max)}</text>}
      {scaleA.cut !== null && <text x={LEFT - 6} y={yA(scaleA.cut) + 4} textAnchor="end" {...muted}>{t.axisMax(scaleA.cut)}</text>}
      <text x={LEFT - 6} y={A.top + A.h + 4} textAnchor="end" {...muted}>0</text>
      <text x={LEFT} y={B.top - 8} {...muted} fontWeight={700}>{t.panels.change}</text>
      <text x={LEFT} y={C.top - 8} {...muted} fontWeight={700}>{t.panels.duration(scaleC.max > 0 ? ko.runHistory.duration(scaleC.max) : null)}</text>
    </svg>
    <div ref={ref} className="trend-scroll" onScroll={onScroll}>
      <svg className="trend-chart" width={W - LEFT} height={H} viewBox={`${LEFT} 0 ${W - LEFT} ${H}`} role="group" aria-label={t.chartLabel}>
        <g aria-hidden="true">
          <line x1={LEFT} x2={W - RIGHT} y1={A.top + A.h} y2={A.top + A.h} stroke="var(--border-strong)" />
          {scaleA.cut !== null && <line x1={LEFT} x2={W - RIGHT} y1={atA(scaleA.at)} y2={atA(scaleA.at)} stroke="var(--border-strong)" strokeDasharray="4 3" />}
          <line x1={LEFT} x2={W - RIGHT} y1={mid} y2={mid} stroke="var(--border-strong)" />
          <line x1={LEFT} x2={W - RIGHT} y1={C.top + C.h} y2={C.top + C.h} stroke="var(--border-strong)" />
          {basisChanges(points).map(({ run, text }) => { const at = LEFT + step * index.get(run)!; return <line key={text} data-basis-line="" x1={at} x2={at} y1={A.top} y2={C.top + C.h} stroke="var(--text-muted)" strokeDasharray="2 4" />; })}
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
            <g aria-hidden="true" data-shortened={a !== null && scaleA.cut !== null && a > scaleA.cut ? '' : undefined}>
              {a === null ? <text x={cx} y={A.top + A.h + 16} {...value} fontSize={13} fill="var(--text-muted)">{t.marks.noNumbers}</text>
                : p.report?.status === 'partial'
                  ? <path d={`M${cx},${yA(a) - 6} L${cx + 6},${yA(a) + 5} L${cx - 6},${yA(a) + 5} Z`} fill="var(--surface)" stroke="var(--warn-line)" strokeWidth={2} />
                  : <circle cx={cx} cy={yA(a)} r={5} fill="var(--accent)" />}
              {a !== null && <text x={cx} y={yA(a) - 9} {...value}>{a}</text>}
              {p.change ? <>
                <Bar x={cx - bar / 2} base={mid} width={bar} room={roomB} value={p.change.new} scale={scaleB} fill="var(--bad-line)" />
                <text x={cx} y={mid - hB(p.change.new) - 3} {...value}>{addedLabel(p)}</text>
                <Bar x={cx - bar / 2} base={mid} width={bar} room={roomB} value={p.change.counts.resolved_observed} scale={scaleB} down fill="var(--ok-line)" />
                <text x={cx} y={mid + hB(p.change.counts.resolved_observed) + 11} {...value}>{resolvedLabel(p)}</text>
              </> : <text x={cx} y={mid + 4} {...value} fontSize={13} fill="var(--text-muted)">{t.marks.notCompared}</text>}
              {d !== null && <Bar x={cx - bar / 2} base={C.top + C.h} width={bar} room={C.h} value={d} scale={scaleC} fill="var(--neutral-line)" />}
              {i % every === 0 && <text x={cx} y={LABELS} textAnchor="middle" {...muted}>{t.axisDate(new Date(p.created_at))}</text>}
            </g>
          </a>;
        })}
      </svg>
    </div>
  </div>;
}

function Legend({ points }: { points: TrendPoint[] }) {
  const l = t.legend;
  const shortened = Object.values(scalesOf(points)).some(s => s.cut !== null);
  return <ul className="plain trend-legend small">
    {[l.completed, l.partial, l.noNumbers, l.line, l.newBar, l.resolvedBar, l.limited, l.notCompared, ...(shortened ? [l.shortened] : [])].map(s => <li key={s}>{s}</li>)}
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
          {(p.report?.merged_findings ?? 0) > 0 && <><br /><small data-merged-findings={p.report!.merged_findings}>{t.merged(p.report!.merged_findings)}</small></>}
          {carried(p) > 0 && <><br /><small data-carried-findings={carried(p)}>{t.carried(carried(p))}</small></>}</>}</td>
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
    {basisChanges(points).map(({ text }) => <p key={text} className="small" data-basis-change>{text}</p>)}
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
      <Legend points={points} />
      <TrendTable points={points} href={run} compareHref={point} />
      {trend?.more && (limit < TREND_MAX_RUNS
        ? <div className="actions"><button type="button" onClick={() => setLimit(TREND_MAX_RUNS)} disabled={busy}>{t.showMore(TREND_MAX_RUNS)}</button></div>
        : <p className="small">{t.olderBeyond(TREND_MAX_RUNS)}</p>)}
    </>}
  </section>;
}
