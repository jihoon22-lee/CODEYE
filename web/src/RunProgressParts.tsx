import { useEffect, useState } from 'react';
import type { RunView } from './api';
import { isTerminalRun } from './format';
import { runProgressKo as r } from './locales/run-progress-ko';
import { formatRoute } from './router';
import { cancelFlow, failureHeadline, formatRecordTime, formatSpan, needsExplanation, quietNotice, serverNowMs, statusSentence, timingText, visibleStages, type StageRecord } from './runProgress';

// The browser's clock, re-read every few seconds while a run is still changing. A finished run
// has no timer at all, and a hidden tab pauses it (the next read happens when it is shown again).
export function useNow(active: boolean, everyMs = 5000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const id = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(id);
  }, [active, everyMs]);
  return now;
}

// Moves the report's own tab to its gap list (in the report of a staged analysis: to what could
// not be done). The report component owns that control and gives it the id of the section it shows; this only activates it, so the report needs no knowledge of
// the run screen. The report sits in an element of class run-report: when it has not drawn the
// control the answer says whether it is still loading or its request failed (it then shows an
// alert and a retry of its own).
export const REPORT_GAPS_ID = 'report-section-gaps';
export const REPORT_NOT_DONE_ID = 'report-section-not_done';
export type GapsResult = 'opened' | 'loading' | 'failed';
export function openReportGaps(root: ParentNode = document): GapsResult {
  const box = root.querySelector('.run-report') ?? root;
  const target = [REPORT_NOT_DONE_ID, REPORT_GAPS_ID].map(id => ({ id, control: box.querySelector<HTMLElement>(`[aria-controls="${id}"]`) })).find(x => x.control !== null);
  const control = target?.control;
  if (!target || !control) return box.querySelector('[role="alert"]') ? 'failed' : 'loading';
  control.click();
  // The tab change renders first; the section is scrolled to on the next frame.
  const scroll = () => (root.querySelector<HTMLElement>(`#${target.id}`) ?? control).scrollIntoView?.({ block: 'start' });
  if (typeof window !== 'undefined' && window.requestAnimationFrame) window.requestAnimationFrame(scroll);
  else scroll();
  return 'opened';
}

// "No new progress" is said only while this page has heard from the server this recently (a view
// or a heartbeat): after a hidden tab, a sleep or a reconnect the shown view may be old, and the
// quiet that grew meanwhile is the page's, not the run's.
export const CONTACT_FRESH_MS = 60_000;

type SentenceProps = {
  run: RunView;
  // When this page received the run view (browser clock); with the view's server reading it gives
  // the server's present time.
  viewAt: number | null;
  // False when this page has not heard from the server lately (hidden tab, failed refresh).
  fresh: boolean;
  // When the server last answered this page (a view or a heartbeat).
  confirmedAt: Date | null;
  id: string;
  canCancel: boolean;
  isAdmin: boolean;
  onShowStages: () => void;
  // The stages of the published report, once this page has read it.
  records: StageRecord[] | null;
};

// The sentence a person reads: what is happening, how long, and whether it has gone quiet. For a
// run that did not finish cleanly the sentence is the headline, with links to the details.
export function RunStatusLine({ run, viewAt, fresh, confirmedAt, id, canCancel, isAdmin, onShowStages, records }: SentenceProps) {
  const final = isTerminalRun(run.status);
  // A run waiting for a person to confirm the node has no running clock either.
  const now = useNow(!final && fresh && run.status !== 'recovery_required');
  const nowMs = serverNowMs(run, viewAt, now);
  const timing = timingText(run, nowMs);
  const heard = confirmedAt !== null && now - confirmedAt.getTime() <= CONTACT_FRESH_MS;
  const quiet = quietNotice(run, nowMs, fresh && heard);
  const explain = needsExplanation(run.status);
  const headline = explain ? failureHeadline(run, records) : null;
  const hasReport = run.reportRevision !== undefined;
  const [gaps, setGaps] = useState<GapsResult>('opened');
  const k = r.headline;
  return <div className="run-now">
    <p id={id} className={explain ? 'run-sentence run-headline' : 'run-sentence'}>
      {headline !== null ? <><strong>{headline.lead}</strong>{headline.rest !== '' && <> {headline.rest}</>}</> : statusSentence(run)}
    </p>
    {headline !== null && (visibleStages(run).length > 0 || hasReport) && <p className="run-links">
      {visibleStages(run).length > 0 && <button type="button" className="linklike" onClick={onShowStages}>{k.toStages}</button>}
      {hasReport && <button type="button" className="linklike" onClick={() => setGaps(openReportGaps())}>{k.toGaps}</button>}
      {gaps !== 'opened' && <span className="small" role="status"> {gaps === 'failed' ? k.gapsFailed : k.gapsLoading}</span>}
    </p>}
    {run.skip && <p className="run-links">
      {run.skip.basis_report_revision !== null
        ? <a href={formatRoute({ view: 'run', projectId: run.project_id, runId: run.skip.basis_run_id, baseline: null })}>{r.skippedBasis(run.skip.basis_report_revision)}</a>
        : <span className="small">{r.skippedBasisGone}</span>}
    </p>}
    {timing !== null && <p className="run-timing small">{timing}</p>}
    {quiet !== null && <div className="notice run-quiet">
      <p><strong>{quiet.cancelling ? r.quiet.cancelling : r.quiet.title(formatSpan(quiet.quietMs))}</strong> {r.quiet.last(formatRecordTime(quiet.lastAt, new Date(nowMs)))}</p>
      {!quiet.cancelling && <p className="small">{r.quiet.reassure} {canCancel ? r.quiet.cancelOption : r.quiet.cancelNotAllowed}{isAdmin ? ` ${r.quiet.admin}` : ''}</p>}
    </div>}
  </div>;
}

// The states a cancel passes through, from the run's status: reload-proof and the same for
// everyone who can read the run.
export function CancelFlow({ status }: { status: string }) {
  const steps = cancelFlow(status);
  if (steps === null) return null;
  const k = r.cancelFlow;
  return <ol className="plain cancel-flow" aria-label={k.label}>
    {steps.map(s => <li key={s.key} className={`cancel-step cs-${s.state}`} aria-current={s.state === 'current' ? 'step' : undefined}>
      <strong>{s.label}</strong> <span className="small">{s.state === 'done' ? k.finished : s.state === 'current' ? k.current : k.waiting}</span>
      {s.detail !== null && <p className="small">{s.detail}</p>}
    </li>)}
  </ol>;
}
