import { useEffect, useState } from 'react';
import { LoadError, Skeleton } from './LoadState';
import type { Api, ProjectTrend as Trend, TrendPoint } from './api';
import { describeError, isKnownRunStatus, runStatusLabel, shorten, type ErrorText } from './format';
import { ko } from './locales/ko';
import { trendKo as t } from './locales/trend-ko';

// The project trend tab (docs/REPORT.md#프로젝트-추세): one small SVG chart and the same values
// as a table. Every number is the server's; a withheld or unknown value is drawn as a mark with
// its reason, never as zero. Shapes and signs carry the meaning; colour only repeats it.

const runName = (iso: string) => ko.projects.runCrumb(new Date(iso), new Date());
const reasonText = (reason: string) => (Object.hasOwn(t.reasons, reason) ? t.reasons[reason]! : t.reasonUnknown(shorten(reason, 40)));
const statusText = (status: string) => `${isKnownRunStatus(status) ? ko.runStatusIcons[status] : ko.runStatusUnknownIcon} ${runStatusLabel(status)}`;
const durationText = (p: TrendPoint) => (p.duration_seconds === null ? null : ko.runHistory.duration(p.duration_seconds));
const actionable = (p: TrendPoint) => p.report?.summary?.actionable_findings ?? null;

// The words a point's link says: the run, its status and every number it has.
export function pointLabel(p: TrendPoint): string {
  const parts = [runName(p.created_at), runStatusLabel(p.status)];
  const n = actionable(p);
  if (n !== null) parts.push(t.pointActionable(n) + (p.report?.status === 'partial' ? ` (${t.pointPartial})` : ''));
  if (p.change) parts.push(t.pointChange(p.change.counts.new, p.change.counts.resolved_observed));
  else if (p.not_comparable_reason) parts.push(reasonText(p.not_comparable_reason));
  const d = durationText(p);
  if (d) parts.push(t.pointDuration(d));
  return t.point(parts);
}

const W = 720, LEFT = 44, RIGHT = 12;
const A = { top: 22, h: 110 }; // action items
const B = { top: 172, h: 76 }; // new (up) and resolved (down) around the middle
const C = { top: 282, h: 44 }; // duration
const LABELS = 346, H = 356;

function TrendChart({ points, href }: { points: TrendPoint[]; href: (runId: string) => string }) {
  // Oldest on the left.
  const ps = [...points].reverse();
  const step = (W - LEFT - RIGHT) / Math.max(ps.length, 1);
  const x = (i: number) => LEFT + step * (i + 0.5);
  const maxA = Math.max(1, ...ps.map(p => actionable(p) ?? 0));
  // The top of the panel leaves room for the value written above the highest point.
  const yA = (v: number) => A.top + A.h - (v / maxA) * (A.h - 16);
  const maxB = Math.max(1, ...ps.flatMap(p => (p.change ? [p.change.counts.new, p.change.counts.resolved_observed] : [])));
  const mid = B.top + B.h / 2;
  const hB = (v: number) => (v / maxB) * (B.h / 2 - 12);
  const maxC = Math.max(1, ...ps.map(p => p.duration_seconds ?? 0));
  const bar = Math.max(4, Math.min(18, step * 0.45));
  const index = new Map(ps.map((p, i) => [p.run_id, i]));
  const every = Math.max(1, Math.ceil(ps.length / 10));
  const muted = { fill: 'var(--text-muted)', fontSize: 11 };
  return <svg className="trend-chart" viewBox={`0 0 ${W} ${H}`} role="group" aria-label={t.chartLabel}>
    <g aria-hidden="true">
      <text x={LEFT} y={A.top - 8} {...muted} fontWeight={700}>{t.panels.actionable}</text>
      <text x={LEFT - 6} y={yA(maxA) + 4} textAnchor="end" {...muted}>{t.axisMax(maxA)}</text>
      <text x={LEFT - 6} y={A.top + A.h + 4} textAnchor="end" {...muted}>0</text>
      <line x1={LEFT} x2={W - RIGHT} y1={A.top + A.h} y2={A.top + A.h} stroke="var(--border)" />
      <text x={LEFT} y={B.top - 8} {...muted} fontWeight={700}>{t.panels.change}</text>
      <line x1={LEFT} x2={W - RIGHT} y1={mid} y2={mid} stroke="var(--border)" />
      <text x={LEFT} y={C.top - 8} {...muted} fontWeight={700}>{t.panels.duration}</text>
      <line x1={LEFT} x2={W - RIGHT} y1={C.top + C.h} y2={C.top + C.h} stroke="var(--border)" />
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
      return <a key={p.run_id} href={href(p.run_id)} aria-label={pointLabel(p)} className="trend-point">
        <title>{pointLabel(p)}</title>
        <rect className="trend-hit" x={cx - step / 2 + 1} y={2} width={Math.max(step - 2, 2)} height={LABELS - 10} rx={4} />
        <g aria-hidden="true">
          {a === null ? <text x={cx} y={A.top + A.h + 16} textAnchor="middle" fontSize={13} fill="var(--text-muted)">✕</text>
            : p.report?.status === 'partial'
              ? <path d={`M${cx},${yA(a) - 6} L${cx + 6},${yA(a) + 5} L${cx - 6},${yA(a) + 5} Z`} fill="var(--surface)" stroke="var(--warn-line)" strokeWidth={2} />
              : <circle cx={cx} cy={yA(a)} r={5} fill="var(--accent)" />}
          {a !== null && <text x={cx} y={yA(a) - 9} textAnchor="middle" fontSize={11} fill="var(--text)">{a}</text>}
          {p.change ? <>
            <rect x={cx - bar / 2} y={mid - hB(p.change.counts.new)} width={bar} height={hB(p.change.counts.new)} fill="var(--bad-line)" />
            <text x={cx} y={mid - hB(p.change.counts.new) - 3} textAnchor="middle" fontSize={11} fill="var(--text)">+{p.change.counts.new}</text>
            <rect x={cx - bar / 2} y={mid} width={bar} height={hB(p.change.counts.resolved_observed)} fill="var(--ok-line)" />
            <text x={cx} y={mid + hB(p.change.counts.resolved_observed) + 11} textAnchor="middle" fontSize={11} fill="var(--text)">−{p.change.counts.resolved_observed}</text>
          </> : <text x={cx} y={mid + 4} textAnchor="middle" fontSize={13} fill="var(--text-muted)">–</text>}
          {d !== null && <rect x={cx - bar / 2} y={C.top + C.h - (d / maxC) * C.h} width={bar} height={(d / maxC) * C.h} fill="var(--neutral-line)" />}
          {i % every === 0 && <text x={cx} y={LABELS} textAnchor="middle" {...muted}>{`${new Date(p.created_at).getMonth() + 1}/${new Date(p.created_at).getDate()}`}</text>}
        </g>
      </a>;
    })}
  </svg>;
}

function Legend() {
  const l = t.legend;
  return <ul className="plain trend-legend small">
    {[l.completed, l.partial, l.noNumbers, l.line, l.newBar, l.resolvedBar, l.notCompared].map(s => <li key={s}>{s}</li>)}
  </ul>;
}

function TrendTable({ points, href }: { points: TrendPoint[]; href: (runId: string) => string }) {
  const c = t.columns;
  const when = new Map(points.map(p => [p.run_id, p.created_at]));
  return <div className="table stack"><table role="table">
    <caption>{t.caption}</caption>
    <thead role="rowgroup"><tr role="row">{[c.run, c.status, c.actionable, c.added, c.resolved, c.unverified, c.duration, c.baseline].map(h => <th key={h} scope="col" role="columnheader">{h}</th>)}</tr></thead>
    <tbody role="rowgroup">{points.map(p => {
      const a = actionable(p);
      const base = p.baseline ? when.get(p.baseline.run_id) : undefined;
      const extra = [p.pull_request !== null ? t.pullRequest(p.pull_request) : null, p.scope === 'paths' ? t.pathsScope : null].filter(Boolean).join(' · ');
      return <tr role="row" key={p.run_id}>
        <th scope="row" role="rowheader" data-label={c.run}><a href={href(p.run_id)}>{runName(p.created_at)}</a>{extra && <><br /><small>{extra}</small></>}</th>
        <td role="cell" data-label={c.status}>{statusText(p.status)}</td>
        <td role="cell" data-label={c.actionable}>{a === null ? (p.report ? reasonText(p.not_comparable_reason ?? '') : t.noValue) : <>{a}{p.report?.status === 'partial' && <> <small>({t.pointPartial})</small></>}</>}</td>
        {p.change ? <>
          <td role="cell" data-label={c.added}>{p.change.counts.new}{p.change.new_with_reason > 0 && <><br /><small>{t.newWithReason(p.change.new_with_reason)}</small></>}</td>
          <td role="cell" data-label={c.resolved}>{p.change.counts.resolved_observed}</td>
          <td role="cell" data-label={c.unverified}>{p.change.counts.absent_unverified}</td>
        </> : <td role="cell" data-label={c.added} colSpan={3}>{t.withheld}: {reasonText(p.not_comparable_reason ?? '')}</td>}
        <td role="cell" data-label={c.duration}>{durationText(p) ?? t.noValue}</td>
        <td role="cell" data-label={c.baseline}>{p.baseline === null ? t.noValue : base ? <a href={href(p.baseline.run_id)}>{t.baselineRun(runName(base))}</a> : <a href={href(p.baseline.run_id)}>{t.baselineOutside}</a>}</td>
      </tr>;
    })}</tbody>
  </table></div>;
}

type Load = { state: 'loading' } | { state: 'failed'; error: ErrorText } | { state: 'ready'; trend: Trend };

export function ProjectTrend({ api, projectId, href }: { api: Api; projectId: string; href: (runId: string) => string }) {
  const [limit, setLimit] = useState(20);
  const [reloads, setReloads] = useState(0);
  const [load, setLoad] = useState<Load>({ state: 'loading' });
  useEffect(() => {
    const controller = new AbortController();
    setLoad(l => (l.state === 'ready' ? l : { state: 'loading' }));
    api.getProjectTrend(projectId, limit, controller.signal).then(
      trend => setLoad({ state: 'ready', trend }),
      e => { if (!controller.signal.aborted) setLoad({ state: 'failed', error: describeError(e) }); },
    );
    return () => controller.abort();
  }, [api, projectId, limit, reloads]);
  const points = load.state === 'ready' ? load.trend.points : [];
  return <section className="panel project-trend" aria-labelledby="trend-title">
    <h2 id="trend-title">{t.title}</h2>
    <p className="small">{t.intro}</p>
    {load.state === 'failed' && <LoadError error={load.error} prefix={t.loadFailed} onRetry={() => setReloads(n => n + 1)} retryLabel={t.reload} />}
    <div aria-live="polite" aria-busy={load.state === 'loading'}>
      {load.state === 'loading' ? <Skeleton label={t.loading} live={false} shape="block" />
        : load.state === 'ready' && points.length === 0 ? <p className="small">{t.empty}</p>
        : load.state === 'ready' && points.length === 1 ? <p className="small">{t.oneRun}</p>
        : load.state === 'ready' && !points.some(p => p.comparable) ? <p className="small" role="note">{t.noneCompared}</p> : null}
    </div>
    {points.length > 0 && <>
      <p className="small">{t.window(points.length)}</p>
      <TrendChart points={points} href={href} />
      <Legend />
      <TrendTable points={points} href={href} />
      {load.state === 'ready' && load.trend.more && limit < 50 && <div className="actions"><button type="button" onClick={() => setLimit(50)}>{t.showMore}</button></div>}
    </>}
  </section>;
}
