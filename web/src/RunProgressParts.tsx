import { useEffect, useState } from 'react';
import type { RunView } from './api';
import { formatClock, isTerminalRun } from './format';
import { runProgressKo as r } from './locales/run-progress-ko';
import { cancelFlow, failureHeadline, needsExplanation, quietNotice, serverNowMs, statusSentence, timingText, visibleStages } from './runProgress';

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

// Moves the report's own tab to its gap list. The report component owns that control and gives
// it the id of the section it shows; this only activates it, so the report needs no knowledge of
// the run screen. Returns false when the report has not been drawn yet.
export const REPORT_GAPS_ID = 'report-section-gaps';
export function openReportGaps(root: ParentNode = document): boolean {
  const control = root.querySelector<HTMLElement>(`[aria-controls="${REPORT_GAPS_ID}"]`);
  if (!control) return false;
  control.click();
  const section = root.querySelector<HTMLElement>(`#${REPORT_GAPS_ID}`);
  (section ?? control).scrollIntoView?.({ block: 'start' });
  return true;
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
};

// The sentence a person reads: what is happening, how long, and whether it has gone quiet. For a
// run that did not finish cleanly the sentence is the headline, with links to the details.
export function RunStatusLine({ run, viewAt, fresh, confirmedAt, id, canCancel, isAdmin, onShowStages }: SentenceProps) {
  const final = isTerminalRun(run.status);
  const now = useNow(!final && fresh);
  const nowMs = serverNowMs(run, viewAt, now);
  const timing = timingText(run, nowMs);
  const heard = confirmedAt !== null && now - confirmedAt.getTime() <= CONTACT_FRESH_MS;
  const quiet = quietNotice(run, nowMs, fresh && heard);
  const explain = needsExplanation(run.status);
  const headline = explain ? failureHeadline(run) : null;
  const hasReport = run.reportRevision !== undefined;
  const [gapsMissing, setGapsMissing] = useState(false);
  const k = r.headline;
  return <div className="run-now">
    <p id={id} className={explain ? 'run-sentence run-headline' : 'run-sentence'}>
      {headline !== null ? <><strong>{headline.lead}</strong>{headline.rest !== '' && <> {headline.rest}</>}</> : statusSentence(run)}
    </p>
    {headline !== null && (visibleStages(run).length > 0 || hasReport) && <p className="run-links">
      {visibleStages(run).length > 0 && <button type="button" className="linklike" onClick={onShowStages}>{k.toStages}</button>}
      {hasReport && <button type="button" className="linklike" onClick={() => setGapsMissing(!openReportGaps())}>{k.toGaps}</button>}
      {gapsMissing && <span className="small" role="status"> {r.headline.gapsLoading}</span>}
    </p>}
    {timing !== null && <p className="run-timing small">{timing}</p>}
    {quiet !== null && <div className="notice run-quiet">
      <p><strong>{quiet.cancelling ? r.quiet.cancelling : r.quiet.title(quiet.minutes)}</strong> {r.quiet.last(formatClock(quiet.lastAt).slice(0, 5))}</p>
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
