// What the run screen says about a run, derived from the structured run view only (status, stage
// states and counts, reason codes, timestamps). No model prose and no free text is read. Every
// function is pure: the clock is a parameter, so a run opened long after it finished shows the
// same words and no ticking time.
import type { RunView, StageView } from './api';
import { cutLine, isStagedProgress, isTerminalRun, partlyByTools, shownStages, stageNames, stagesAtWork, undoneStages } from './format';
import { ko as t } from './locales/ko';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { runProgressKo as r } from './locales/run-progress-ko';
import { codeText } from './locales/codeLabels';

// A final run no longer changes; a run in one of these states is being worked on by a node.
const WORKING = new Set(['preparing', 'running', 'finalizing', 'cancel_requested', 'cancelling']);
export const isWorking = (status: string) => WORKING.has(status);
// Headline statuses: the run did not finish cleanly or needs a person.
const NEEDS_EXPLANATION = new Set(['failed', 'partial', 'cancelled', 'recovery_required', 'timed_out']);
export const needsExplanation = (status: string) => NEEDS_EXPLANATION.has(status);

// The stages as the list shows them.
export function visibleStages(run: RunView): StageView[] {
  const s = run.progress.stages;
  return s?.detail === 'recorded' ? shownStages(s.stages) : [];
}

// Whether the run is a staged analysis: its stages have their own names, phrases and pace.
export const isStagedRun = (run: RunView): boolean => isStagedProgress(run.progress.stages?.stages ?? []);

const phraseOf = (key: string, staged: boolean): { now: string; unit: string | null } => {
  const phrases = staged ? analysisStagesKo.phrases : r.stagePhrases;
  return Object.hasOwn(phrases, key) ? phrases[key]! : { now: r.stageUnknownNow, unit: null };
};

// The stage in words that never carry a raw key: an unknown key reads as "an unknown stage".
export function plainStage(key: string, staged = false): string {
  const names = stageNames(staged);
  return Object.hasOwn(names, key) ? names[key]! : r.stageNounUnknown;
}

// --- clock ---

// The server's idea of "now": its own reading time (checked_at) plus the time since this page
// received that reading. The browser's clock may differ from the server's by minutes; only the
// time that passed here is taken from it. Without a reading the browser's clock stands in.
export function serverNowMs(run: RunView, viewAt: number | null, now: number): number {
  const checked = run.progress.stages?.checked_at;
  const at = checked ? Date.parse(checked) : NaN;
  if (viewAt === null || Number.isNaN(at)) return now;
  return at + Math.max(0, now - viewAt);
}

// A span at the grain a person reads (less than a minute, minutes, hours, days).
export function formatSpan(ms: number): string {
  const minutes = Math.max(0, Math.floor(ms / 60_000));
  const k = r.timing;
  if (minutes < 1) return k.lessThanMinute;
  if (minutes < 60) return k.minutes(minutes);
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return k.hours(hours, minutes % 60);
  return k.days(Math.floor(hours / 24), hours % 24);
}

// How long a finished run took, exact to the second below an hour.
export function formatDurationSeconds(seconds: number): string {
  const k = r.timing;
  if (seconds < 60) return k.seconds(seconds);
  if (seconds < 3600) return k.minutesSeconds(Math.floor(seconds / 60), seconds % 60);
  const minutes = Math.floor(seconds / 60);
  return formatSpan(minutes * 60_000);
}

const ms = (iso: string | null | undefined): number | null => {
  if (!iso) return null;
  const v = Date.parse(iso);
  return Number.isNaN(v) ? null : v;
};

// A recorded time in the viewer's time zone: the clock alone for today, with the date otherwise.
export function formatRecordTime(at: Date, now: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  const clock = `${pad(at.getHours())}:${pad(at.getMinutes())}`;
  const sameDay = at.getFullYear() === now.getFullYear() && at.getMonth() === now.getMonth() && at.getDate() === now.getDate();
  return sameDay ? clock : r.timing.dated(at.getMonth() + 1, at.getDate(), clock);
}

// "대기 3분째", "시작한 지 12분", "걸린 시간 12분 30초"; null when the run view lacks the times
// (an older server) or when there is nothing honest to say.
export function timingText(run: RunView, nowMs: number, now: Date = new Date(nowMs)): string | null {
  const k = r.timing;
  // A run waiting for a person to confirm the node has no running clock: when it last recorded
  // something is the honest fact.
  if (run.status === 'recovery_required') {
    const last = ms(run.progress.stages?.last_event_at);
    return last === null ? null : r.recovery.lastRecord(formatRecordTime(new Date(last), now));
  }
  if (isTerminalRun(run.status)) {
    return run.duration_seconds == null ? null : k.took(formatDurationSeconds(run.duration_seconds));
  }
  if (run.status === 'queued') {
    // A run put back in the queue waits from its latest event, not from the first request.
    const since = ms(run.progress.stages?.last_event_at) ?? ms(run.created_at);
    if (since === null) return null;
    const waited = nowMs - since;
    return waited < 60_000 ? k.waitingJustNow : k.waiting(formatSpan(waited));
  }
  const started = ms(run.started_at);
  if (started !== null) {
    const elapsed = nowMs - started;
    return elapsed < 60_000 ? k.runningJustNow : k.running(formatSpan(elapsed));
  }
  const requested = ms(run.created_at);
  return requested === null ? null : k.requested(formatSpan(nowMs - requested));
}

// --- no new progress ---

// After this much time without a new progress record the screen says so. A step such as a large
// build or one long model call writes nothing while it runs, so the quiet that is ordinary
// differs by stage. These are judgments, not measurements: the notice only reports what the page
// knows and never says the run is stuck. An unknown stage gets the longest value.
const MINUTE = 60_000;
export const QUIET_AFTER_MS: Record<string, number> = {
  source: 3 * MINUTE,
  environment: 3 * MINUTE,
  documents: 5 * MINUTE,
  static_analysis: 5 * MINUTE,
  build: 10 * MINUTE,
  test: 10 * MINUTE,
  code_review: 15 * MINUTE,
  report: 3 * MINUTE,
};
// A staged analysis: one conversation of a stage may take half an hour, and a stage that opens
// several of them records only its end unless it tells each one.
const STAGED_QUIET_AFTER_MS: Record<string, number> = { source: 3 * MINUTE, test: 60 * MINUTE, code_review: 60 * MINUTE, conformance: 60 * MINUTE, app: 60 * MINUTE, recheck: 60 * MINUTE };
const STAGED_QUIET_MS = 30 * MINUTE;
const quietAfter = ({ key, conversation }: StageView, staged: boolean): number =>
  staged ? (conversation === null ? STAGED_QUIET_AFTER_MS[key] : undefined) ?? STAGED_QUIET_MS : Object.hasOwn(QUIET_AFTER_MS, key) ? QUIET_AFTER_MS[key]! : QUIET_UNKNOWN_MS;
const QUIET_DEFAULT_MS = 3 * MINUTE;
const QUIET_UNKNOWN_MS = 15 * MINUTE;
const QUIET_CANCEL_MS = 3 * MINUTE;

export type QuietNotice = { quietMs: number; lastAt: Date; cancelling: boolean };

// The notice is for a run a node is working on, from the time of its latest recorded event (the
// server's own number, which carries no heartbeat). With several stages running, the longest
// threshold counts. The caller passes fresh=false when this page has not heard from the server
// recently (hidden tab, failed refresh): then the page, not the run, is what is quiet.
export function quietNotice(run: RunView, nowMs: number, fresh: boolean): QuietNotice | null {
  if (!fresh || !isWorking(run.status)) return null;
  const last = ms(run.progress.stages?.last_event_at);
  if (last === null) return null;
  const cancelling = run.status === 'cancel_requested' || run.status === 'cancelling';
  let limit = QUIET_DEFAULT_MS;
  if (cancelling) limit = QUIET_CANCEL_MS;
  else {
    const running = stagesAtWork(visibleStages(run));
    if (running.length > 0) limit = Math.max(...running.map(x => quietAfter(x, isStagedRun(run))));
  }
  const quiet = nowMs - last;
  if (quiet < limit) return null;
  return { quietMs: quiet, lastAt: new Date(last), cancelling };
}

// --- the sentence ---

// A stage of a staged analysis counts the conversations it holds; with one task and none told it
// has nothing to count: it runs or it has ended.
function stageCount(st: StageView, staged: boolean): string {
  if (st.conversation !== null) return ` ${analysisStagesKo.conversation(st.conversation.number, st.conversation.total)}.`;
  const { unit } = phraseOf(st.key, staged);
  if (unit === null || (st.planned === null && st.finished === 0) || (staged && (st.planned ?? 0) < 2)) return '';
  return ' ' + r.count(unit, st.finished, st.planned);
}

// What is happening now, in one or two sentences, with the counts. Used as the visible status
// line and as the bar's text alternative.
export function statusSentence(run: RunView): string {
  const status = run.status;
  const p = run.progress;
  if (status === 'queued') {
    const reason = p.waiting_reason;
    if (reason === null) return r.queued;
    return Object.hasOwn(t.runs.waitingLabels, reason) ? t.runs.waitingLabels[reason]! : r.queuedUnknownReason;
  }
  if (status === 'cancel_requested') return r.cancelRequested;
  if (status === 'cancelling') return r.cancelling;
  if (needsExplanation(status)) return failureHeadline(run).text;
  if (status === 'skipped') return r.skipped;
  if (isTerminalRun(status)) return run.reportRevision === undefined ? r.completed : r.completedReport;
  if (status === 'preparing' || status === 'running' || status === 'finalizing') return workingSentence(run);
  return r.unknownStatus;
}

function workingSentence(run: RunView): string {
  const stages = visibleStages(run);
  const staged = isStagedRun(run);
  const running = stagesAtWork(stages);
  if (running.length > 0) {
    return running.map((st, i) => {
      const phrase = phraseOf(st.key, staged).now;
      return (i === 0 ? phrase : r.alsoRunning(phrase)) + stageCount(st, staged);
    }).join(' ');
  }
  if (run.status === 'preparing') return r.preparing;
  if (run.status === 'finalizing') return r.finalizing;
  if (stages.length === 0) return r.runningUnrecorded(t.runs.tasksValue(run.progress.completed_tasks, run.progress.total_tasks));
  if (stages.some(x => x.state === 'plan_pending')) return r.planning;
  return r.between;
}

// What the live region says: the sentence without the counts, so a stage or status change is
// announced and a tick of the count is not.
export function announcement(run: RunView | null): string {
  if (run === null) return r.loading;
  const status = run.status;
  if (status === 'queued' || status === 'cancel_requested' || status === 'cancelling' || needsExplanation(status) || isTerminalRun(status)) return statusSentence(run);
  if (status === 'preparing' || status === 'running' || status === 'finalizing') {
    const running = stagesAtWork(visibleStages(run));
    if (running.length > 0) return running.map(st => phraseOf(st.key, isStagedRun(run)).now).join(' ');
    return workingSentence(run);
  }
  return r.unknownStatus;
}

// --- why it did not finish ---

export type Headline = {
  // text is lead and rest in one line; the screen sets the lead (what happened) apart from the rest.
  text: string;
  lead: string;
  rest: string;
  // The first stage that did not succeed, or null when no stage says so.
  stageKey: string | null;
};

const NOT_SUCCESS = new Set(['failed', 'partial', 'cancelled']);

// The first stage (in the fixed order) whose state is a failure, a partial result or a
// cancellation; failing that, one whose state this screen does not know.
export function firstUnfinished(run: RunView): StageView | null {
  const stages = visibleStages(run);
  return stages.find(x => NOT_SUCCESS.has(x.state) && !partlyByTools(x))
    ?? stages.find(x => !Object.hasOwn(t.stages.states, x.state))
    ?? null;
}

// One line under the badge for a run that failed, finished in part, was cancelled, timed out or
// needs a person to confirm the node's cleanup. The reason is the stage's first reason code in
// the shared catalog's words (with its hint); a code the catalog lacks is not shown raw here.
export function failureHeadline(run: RunView, records: StageRecord[] | null = null): Headline {
  if (run.status === 'recovery_required') return recoveryHeadline(run);
  if (run.status === 'partial' && isStagedRun(run)) return stagedPartialHeadline(run, records);
  const h = r.headline;
  const stage = firstUnfinished(run);
  if (run.status === 'cancelled' && stage?.reasons.includes('profile_replaced')) return { text: h.profileReplaced, lead: h.profileReplaced, rest: '', stageKey: null };
  // A partial run whose stages were only skipped names the skipped stage instead.
  const skipped = stage === null && run.status === 'partial' ? visibleStages(run).find(x => x.state === 'skipped') ?? null : null;
  const target = stage ?? skipped;
  const noun = target === null ? null : r.stageNoun(plainStage(target.key, isStagedRun(run)));
  const parts: string[] = [];
  const hasReport = run.reportRevision !== undefined;
  switch (run.status) {
    case 'partial':
      parts.push(h.partial);
      if (noun !== null) parts.push(skipped !== null ? h.skippedAt(noun) : h.notFinished(noun));
      break;
    case 'cancelled':
      parts.push(h.cancelled);
      if (noun !== null) parts.push(h.failedAt(noun));
      break;
    case 'timed_out':
      parts.push(h.timedOut);
      if (noun !== null) parts.push(h.failedAt(noun));
      break;
    default:
      parts.push(h.failed);
      parts.push(noun === null ? h.noStage : h.failedAt(noun));
  }
  if (target !== null) {
    const code = target.reasons[0];
    if (code !== undefined) parts.push(reasonSentence(code));
    const timedOut = target.counts['timed_out'] ?? 0;
    if (timedOut > 0) parts.push(h.timedOutCount(timedOut));
  }
  if (run.status === 'partial') parts.push(hasReport ? h.reportKept : h.reportNone);
  else if (run.status === 'cancelled' && hasReport) parts.push(h.reportSoFar);
  return { text: parts.join(' '), lead: parts[0]!, rest: parts.slice(1).join(' '), stageKey: target?.key ?? null };
}

// What the published report says of a stage: its state and, unless it is done, why.
export type StageRecord = { id: string; status: string; reason?: string };

// A staged analysis that finished in part says what its report says: the stages whose record is
// partial or not done, and the first one's own reason. The report has the words of the reason; until
// it is read, only the code of a stage none of whose tasks ran is the stage's own. The codes of the
// tools a stage could not run belong to the stage's row.
function stagedPartialHeadline(run: RunView, records: StageRecord[] | null): Headline {
  const h = r.headline;
  const record = new Map((records ?? []).map(x => [x.id, x]));
  const stages = visibleStages(run).map(x => ({ ...x, record_status: record.get(x.key)?.status ?? x.record_status }));
  const undone = undoneStages(stages);
  const first = undone[0];
  const parts = [h.partial];
  if (first !== undefined) {
    const names = undone.map(x => plainStage(x.key, true));
    parts.push(h.notFinished(names.length === 1 ? r.stageNoun(names[0]!) : analysisStagesKo.several(names)));
    const why = (x: StageView): string | null => {
      const said = cutLine(record.get(x.key)?.reason ?? null, 160).replace(/\.$/, '');
      if (said !== '') return h.reasonText(said);
      const code = x.record_status === null || x.state === 'skipped' ? x.reasons[0] : undefined;
      return code === undefined ? null : reasonSentence(code);
    };
    const reason = why(first);
    // Said of several stages, one reason reads as the reason of them all.
    if (reason !== null) parts.push(undone.every(x => why(x) === reason) ? reason : analysisStagesKo.reasonOf(names[0]!, reason));
  } else if (stages.every(x => x.key === 'source' || x.record_status !== null)) parts.push(analysisStagesKo.toolsOnly);
  parts.push(run.reportRevision !== undefined ? h.reportKept : h.reportNone);
  return { text: parts.join(' '), lead: parts[0]!, rest: parts.slice(1).join(' '), stageKey: first?.key ?? null };
}

// --- recovery_required ---

// The headline of a run that waits for a person to confirm the node's cleanup: what happened by
// the server's cause, and the stage that was still running when it happened. The last stage is
// named only while a stage is recorded as running; when every stage has ended (the node finished
// and only its cleanup is unconfirmed) no stage is named, because none was cut short.
function recoveryHeadline(run: RunView): Headline {
  const h = r.headline;
  const cause = run.recovery?.cause;
  const lead = run.recovery?.on_confirm === 'finish' ? (run.reportRevision !== undefined ? h.recoveryFinished : h.recoveryFinishedNoReport)
    : cause === 'lease_expired' ? h.recoveryUnresponsive : cause === 'cleanup_unconfirmed' ? h.recoveryCleanup : h.recovery;
  const running = stagesAtWork(visibleStages(run));
  const last = running.length > 0 ? running[running.length - 1]! : null;
  const rest = last === null ? '' : h.lastStage(r.stageNoun(plainStage(last.key, isStagedRun(run))));
  return { text: rest === '' ? lead : `${lead} ${rest}`, lead, rest, stageKey: last?.key ?? null };
}

export type RecoveryNote = { text: string; task: string | null; code: string };
export type RecoveryExplanation = {
  // What happened, in plain words, by cause.
  what: string;
  // Why the node could not confirm its cleanup: one plain sentence per note (a code this screen
  // does not know reads as a neutral sentence); empty for a lost node.
  notes: RecoveryNote[];
  // The node finished but sent no reason (an agent that predates the notes).
  notesMissing: boolean;
  // The system's terms for the disclosure.
  technical: string;
  // Confirming ends the run with the results it already has (on_confirm finish): nothing runs
  // again. False for every other run and for a server that does not say.
  finish: boolean;
};

// What the recovery question says about why the run waits, from run.recovery only.
export function recoveryExplanation(run: RunView | null): RecoveryExplanation {
  const k = r.recovery;
  const rec = run?.recovery;
  const finish = rec?.on_confirm === 'finish';
  if (rec?.cause === 'lease_expired') return { what: k.whatUnresponsive, notes: [], notesMissing: false, technical: k.technicalUnresponsive, finish };
  if (rec?.cause !== 'cleanup_unconfirmed') return { what: k.what, notes: [], notesMissing: false, technical: k.technicalBody, finish };
  const notes = rec.cleanup_notes.map(n => ({
    text: Object.hasOwn(k.notes, n.code) ? k.notes[n.code]! : k.noteUnknown,
    task: n.task_key ?? null,
    code: n.code,
  }));
  const what = !finish ? k.whatCleanup : run?.reportRevision !== undefined ? k.whatFinished : k.whatFinishedNoReport;
  return { what, notes, notesMissing: notes.length === 0, technical: k.technicalCleanup, finish };
}

// A reason code as one plain sentence: the shared label without its trailing qualifier in
// parentheses ("… (미지원, 0건 통과 아님)": the stage row keeps the full label), then the hint of
// where to act. A code the catalog lacks is not shown raw.
function reasonSentence(code: string): string {
  const h = r.headline;
  const label = codeText(code);
  if (label === null) return h.reasonUnknown;
  const plain = label.replace(/\s*\([^()]*\)\s*$/, '').trim();
  const base = code.split(':')[0]!;
  const hint = Object.hasOwn(t.stages.reasonHints, base) ? t.stages.reasonHints[base]! : null;
  return h.reason(plain === '' ? label : plain, hint);
}

// --- cancel flow ---

export type CancelStep = { key: 'requested' | 'stopping' | 'done'; label: string; detail: string | null; state: 'done' | 'current' | 'todo' };

// The states a cancel passes through, read from the run's status so a reload shows the same.
// A queued run can be cancelled in one step and a cancel can end in recovery_required; neither
// is a step of this list.
export function cancelFlow(status: string): CancelStep[] | null {
  if (status !== 'cancel_requested' && status !== 'cancelling') return null;
  const k = r.cancelFlow;
  const requested = status === 'cancel_requested';
  return [
    { key: 'requested', label: k.requested, detail: requested ? k.requestedNow : null, state: requested ? 'current' : 'done' },
    { key: 'stopping', label: k.stopping, detail: requested ? null : k.stoppingNow, state: requested ? 'todo' : 'current' },
    { key: 'done', label: k.done, detail: null, state: 'todo' },
  ];
}
