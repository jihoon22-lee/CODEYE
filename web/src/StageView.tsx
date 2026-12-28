import { Fragment, useId, useState, type ReactNode } from 'react';
import type { PhaseView, Project, StageSummary, StageView } from './api';
import { Time } from './CopyText';
import { formatClock, formatInstant, isStagedProgress, isTerminalRun, runStatusText, shorten, shownStages, stageName, stageStateText, stagesAtWork, partlyByTools, undoneStages } from './format';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';
import { reasonWithHint } from './reasonHints';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { formatRecordTime, formatSpan } from './runProgress';

const s = t.stages;

export function countsText(counts: Record<string, number>): string {
  return Object.entries(counts)
    .filter(([, n]) => n > 0)
    .map(([k, n]) => s.count(Object.hasOwn(s.countLabels, k) ? s.countLabels[k]! : shorten(k, 40), n))
    .join(' · ');
}
// A reason code in words from the shared catalog with the hint of where to act. A code this
// screen does not know (a newer server) reads as an unknown reason, never as a bare code.
export const reasonText = (code: string): string => s.reasonLabel(reasonWithHint(code) ?? s.unknownReason(shorten(code, 80)));
export const progressText = (st: StageView): string =>
  st.planned === null ? s.finishedOnly(st.finished) : s.finishedOfPlanned(st.finished, st.planned);

// Run detail: ordered stages, each expandable by a real button (keyboard accessible). A staged
// analysis is one numbered column, so its order reads from top to bottom.
// showTimes=false leaves the record times to the caller's details.
export function StageList({ summary, runStatus, confirmedAt, showTimes = true }: { summary: StageSummary | undefined; runStatus: string; confirmedAt?: Date | null; showTimes?: boolean }) {
  const body = (() => {
    if (!summary || summary.detail === 'not_recorded') return <p>{s.unrecordedWithStatus(runStatusText(runStatus))}</p>;
    if (summary.detail !== 'recorded') return <p>{s.unknownDetail(shorten(summary.detail, 40))}</p>;
    const stages = shownStages(summary.stages);
    if (stages.length === 0) return <p>{s.noStages}</p>;
    const staged = isStagedProgress(stages);
    const now = stagesAtWork(stages);
    if (staged && summary.phases) {
      const source = stages.find(s => s.key === 'source');
      const byKey = new Map(stages.map(st => [st.key, st]));
      return <>
        {source && <ul className="plain stages"><StageItem stage={source} runStatus={runStatus} staged now={now.includes(source)} /></ul>}
        <ol className="plain phase-list" aria-label={analysisStagesKo.phaseList}>{summary.phases.map(p =>
          <li key={p.key}><details>
            <summary><strong>{analysisStagesKo.phases[p.key]}</strong>
              <span>{phaseState(p, runStatus)}</span>
              {p.planned !== null && p.planned > 0 && <small>{analysisStagesKo.finishedOf(p.finished, p.planned)}</small>}
            </summary>
            <ul className="plain stages">{p.stages.map(key =>
              <StageItem key={key} stage={byKey.get(key)!} runStatus={runStatus} staged now={byKey.get(key)!.state === 'running'} />)}</ul>
          </details></li>)}</ol>
      </>;
    }
    return <ol className={staged ? 'plain stages stages-numbered' : 'plain stages'}>{stages.map(st => <StageItem key={st.key} stage={st} runStatus={runStatus} staged={staged} now={now.includes(st)} />)}</ol>;
  })();
  // Relative times read faster; the exact time stays in the title and the datetime attribute.
  const times: ReactNode[] = !showTimes ? [] : [
    summary?.last_event_at ? <>{s.lastEvent} <Time iso={summary.last_event_at} /></> : null,
    summary?.checked_at ? <>{s.checkedAt} <Time iso={summary.checked_at} /></> : null,
    confirmedAt ? s.lastConfirmed(formatClock(confirmedAt)) : null,
  ].filter(x => x !== null);
  return <div className="stage-summary">
    <h4>{s.title}</h4>
    {body}
    {times.length > 0 && <p className="small">{times.map((x, i) => <Fragment key={i}>{i > 0 && ' · '}{x}</Fragment>)}</p>}
  </div>;
}

function phaseState(phase: PhaseView, status: string) {
  if (phase.state === 'running') {
    if (status === 'recovery_required') return rp.recovery.unconfirmedStage;
    if (status === 'cancel_requested' || status === 'cancelling') return rp.recovery.stoppingStage;
  }
  if (phase.state === 'succeeded' && !phase.record_status) return analysisStagesKo.resultUnknown;
  if (phase.record_status && ['succeeded', 'partial'].includes(phase.state) && Object.hasOwn(analysisStagesKo.recordStatus, phase.record_status)) {
    return analysisStagesKo.recordStatus[phase.record_status];
  }
  return stageStateText(phase.state);
}

// What the record of an ended stage says, as the look of its row.
const RECORD_LOOK: Record<string, string> = { done: 'succeeded', partial: 'partial', not_done: 'skipped', not_applicable: 'no_tasks' };

// A stage stored as running while the run is being stopped, or while the service cannot tell
// whether its work stopped, is not shown as running.
function stateLabel(stage: StageView, runStatus: string, staged: boolean, now: boolean): string {
  if (stage.state === 'running') {
    if (!now) return analysisStagesKo.ahead;
    if (runStatus === 'recovery_required') return rp.recovery.unconfirmedStage;
    if (runStatus === 'cancel_requested' || runStatus === 'cancelling') return rp.recovery.stoppingStage;
  }
  const record = stage.record_status;
  if (record !== null && Object.hasOwn(analysisStagesKo.recordStatus, record)) return `${analysisStagesKo.recordIcon[record]!} ${analysisStagesKo.recordStatus[record]!}`;
  if (staged && Object.hasOwn(analysisStagesKo.states, stage.state) && !stage.reasons.includes('inputs_unchanged')) return analysisStagesKo.states[stage.state]!;
  return stageStateText(stage.state);
}

// What a row of a staged analysis says beside the state: how far the stage is (the conversation it
// holds, or how many of its tasks have ended; a stage with one task has nothing to count) and its time.
function rowFacts(stage: StageView, now: boolean): string {
  const facts: string[] = [];
  const running = stage.state === 'running';
  if (stage.conversation !== null) facts.push(analysisStagesKo.conversation(stage.conversation.number, stage.conversation.total));
  else if (stage.planned !== null && stage.planned > 1 && (running || stage.finished < stage.planned) && stage.finished + (running ? 1 : 0) > 0) facts.push(analysisStagesKo.finishedOf(stage.finished, stage.planned));
  if (now && stage.started_at) facts.push(analysisStagesKo.since(formatRecordTime(new Date(stage.started_at), new Date())));
  if (stage.started_at && stage.finished_at) facts.push(analysisStagesKo.took(formatSpan(Date.parse(stage.finished_at) - Date.parse(stage.started_at))));
  return facts.join(' · ');
}

function StageItem({ stage, runStatus, staged, now }: { stage: StageView; runStatus: string; staged: boolean; now: boolean }) {
  const [open, setOpen] = useState(false);
  const panel = useId();
  const name = stageName(stage.key, staged);
  const counts = countsText(stage.counts);
  const known = Object.hasOwn(s.states, stage.state);
  const facts = staged ? rowFacts(stage, now) : '';
  const look = stage.record_status !== null && Object.hasOwn(RECORD_LOOK, stage.record_status) ? RECORD_LOOK[stage.record_status]! : !known ? 'unknown' : stage.state === 'running' && !now ? 'waiting' : stage.state;
  return <li className={`stage st-${look}${staged && stage.key === 'source' ? ' stage-before' : ''}`} aria-current={staged && now ? 'step' : undefined}>
    <button type="button" className="stage-toggle" aria-expanded={open} aria-controls={panel} onClick={() => setOpen(v => !v)}>
      <strong>{name}</strong> <span>{stateLabel(stage, runStatus, staged, now)}</span>{facts !== '' && <> <small>{facts}</small></>}
    </button>
    {(counts !== '' || stage.reasons.length > 0) && <ul className="stage-notes">
      {counts !== '' && <li>{counts}</li>}
      {stage.reasons.map(r => <li key={r}>{reasonText(r)}</li>)}
    </ul>}
    <div id={panel} hidden={!open}>
      <ul className="plain small">
        <li>{progressText(stage)}</li>
        {!staged && <li>{s.succeededCount(stage.succeeded)}</li>}
        <li>{stage.started_at ? s.startedAt(formatInstant(stage.started_at)) : s.notStarted}</li>
        {stage.finished_at && <li>{s.finishedAt(formatInstant(stage.finished_at))}</li>}
      </ul>
    </div>
  </li>;
}

// Project list: representative run status, all concurrently active stages, other active runs.
export function ProjectActivity({ project }: { project: Project }) {
  const a = project.activity;
  if (!a) {
    // Server without the stage fields: only the last run's status is known.
    if (!project.last_run) return <p className="small activity">{s.noRun}</p>;
    return <p className="small activity">{runStatusText(project.last_run.status)} · {s.unrecorded}</p>;
  }
  if (!a.run) return <p className="small activity">{s.noRun}</p>;
  const status = a.run.status;
  const parts: string[] = [];
  if (a.detail === null || a.detail === 'not_recorded') parts.push(s.unrecorded);
  else if (a.detail !== 'recorded') parts.push(s.unknownDetail(shorten(a.detail, 40)));
  else {
    const stages = shownStages(a.stages);
    const staged = isStagedProgress(stages);
    const running = stagesAtWork(stages);
    const attention = stages.filter(x => x.state !== 'running' && !partlyByTools(x) && (['failed', 'partial', 'cancelled'].includes(x.state) || !Object.hasOwn(s.states, x.state)));
    if (running.length > 0) running.forEach(x => parts.push(s.activeNow(stageName(x.key, staged))));
    const undone = staged ? undoneStages(stages) : [];
    // A stage its record says was not done has ended: its state names no trouble.
    const byRecord = undone.length === 1 && undone[0]!.record_status !== null;
    if (undone.length > 1) parts.push(analysisStagesKo.undone(analysisStagesKo.several(undone.map(x => stageName(x.key, true)))));
    else if (byRecord) parts.push(analysisStagesKo.undone(stageName(undone[0]!.key, true)));
    else if (attention.length > 0) attention.forEach(x => parts.push(s.attention(stageName(x.key, staged), stageStateText(x.state))));
    else if (running.length === 0 && !isTerminalRun(status)) {
      const waiting = stages.filter(x => x.state === 'waiting');
      // A queued run has no plan yet, so its task stages are always plan_pending:
      // the waiting reason is what the reader needs, and nothing has started.
      if (status === 'queued') {
        const r = a.waiting_reason;
        parts.push(r ? (Object.hasOwn(t.runs.waitingLabels, r) ? t.runs.waitingLabels[r]! : shorten(r, 80)) : s.noStarted);
      } else if (stages.some(x => x.state === 'plan_pending')) parts.push(s.planPending);
      else if (waiting.length > 0) (staged ? waiting.slice(0, 1) : waiting).forEach(x => parts.push(s.waitingFor(stageName(x.key, staged))));
      else parts.push(s.noStarted);
    }
  }
  return <div className="small activity">
    <p>{[runStatusText(status), ...parts].join(' · ')}</p>
    {a.other_active_runs > 0 && <p>{s.otherActive(a.other_active_runs)}</p>}
  </div>;
}

// The latest published report opens on its own run's screen in the app (the list names that run).
export function LastReportLink({ project, href }: { project: Project; href: (runId: string) => string }) {
  const r = project.activity?.last_report;
  if (!r) return null;
  return <a className="small-button button-link" href={href(r.run_id)}>{s.lastReport}</a>;
}
