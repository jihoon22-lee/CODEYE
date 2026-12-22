import { BaselinePicker } from './RunHistory';
import { lazy, Suspense, useEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ApiError, RUN_BODY, STAGED_RUN_BODY, TEST_RUN_BODY, type AnalysisChoices, type Api, type ManualRunBody, type OperatorRecovery, type Project, type RetryAck, type RunAck, type RunProgress, type RunTrigger, type RunView, type Setup } from './api';
import { hostSideHint, improvementHints, operatorHints, type Hint } from './improve';
import type { AnalysisReport } from './analysisReport';
import { canCancelRun, describeError, roleLabel, formatClock, formatInstant, isKnownRunStatus, isTerminalRun, isStagedProgress, runStatusLabel, shorten, stageName, stageStateText, type ErrorText } from './format';
import type { Idempotency } from './idempotency';
import { ko as t } from './locales/ko';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { findingActionsKo as fa } from './locales/finding-actions-ko';
import { announcement, isWorking, recoveryExplanation, type RecoveryExplanation } from './runProgress';
import { CancelFlow, RunStatusLine } from './RunProgressParts';
import type { StreamMode } from './runStream';
import { StageList } from './StageView';
import { CopyText } from './CopyText';
import { useRunPolling } from './useRunPolling';
import { reportKo } from './locales/report-ko';

// The report's screen is most of the app's code; it loads when a run with a report is opened.
const ReportPanel = lazy(() => import('./ReportPanel').then(m => ({ default: m.ReportPanel })));
import { PullRequestPanel } from './PullRequestPanel';
import { requestedRunScope, RunScopeField } from './RunScopeField';
import { StagedNote } from './StagedChoice';

export function ErrorNote({ error }: { error: ErrorText }) {
  return <p role="alert" className="error">{error.message}{error.detail ? <> {error.detail}</> : null}{error.requestId ? <small> {t.errors.requestId(error.requestId)}</small> : null}</p>;
}

// onRunChange lets the project list re-read its aggregate after this run was accepted or changed state.
// onOpenRun puts a run this panel started (or a retry's new run) into the address; baseline is the
// comparison base the address names for the open run's report.
type Props = {
  api: Api; userId: string; project: Project; idempotency: Idempotency; openRunId?: string | null; onRunChange?: () => void; setup?: Setup | null;
  claimReportLanding?: (runId: string) => boolean; onOpenRun?: (runId: string) => void; baseline?: string | null;
  // isAdmin: the signed-in user runs the service (the quiet-run notice then names where to look).
  isAdmin?: boolean;
  // onBaseline: the run's address may name a comparison base (a run route); offered once the run
  // has finished with a report.
  onBaseline?: (baseline: string | null) => void;
  // finding: the report finding the address names for one run (id null: the run alone);
  // findingHref: the shareable address of a finding of a run's report.
  finding?: { runId: string; id: string | null } | null;
  findingHref?: (runId: string, findingId: string) => string;
  // comparisonRunId: the run whose report the address opens at its comparison (the trend's links).
  comparisonRunId?: string | null;
  // actionsTarget: the project header's action area; the start buttons go there when it is given.
  // Left out (undefined), the buttons stay in the panel; null means the header exists but its area
  // is not mounted yet, and the buttons wait for it rather than appear in the panel and then move.
  actionsTarget?: HTMLElement | null;
  // runScreen: the panel is a run's own screen; its heading stays for assistive technology only
  // (the run's own heading leads), the settings still serve the header's start button.
  runScreen?: boolean;
  // onRunTime: when the shown run was requested, once its view is read (the run screen names it so).
  onRunTime?: (runId: string, requestedAt: string) => void;
  // settingsTarget: where the analysis settings go (beside the project details in the header, on
  // one row, so the run's status starts higher). The same place on the analysis tab and the run
  // screen, so moving between them keeps the settings as they are. Undefined and null as for
  // actionsTarget.
  settingsTarget?: HTMLElement | null;
};

export function RunPanel({ api, userId, project, idempotency, openRunId = null, onRunChange, setup = null, claimReportLanding, onOpenRun, baseline = null, onBaseline, finding = null, findingHref, comparisonRunId = null, isAdmin = false, actionsTarget, runScreen = false, onRunTime, settingsTarget }: Props) {
  const [runId, setRunId] = useState<string | null>(null);
  // Another run chosen from outside (the address) replaces the one this panel started.
  useEffect(() => setRunId(null), [openRunId]);
  // A retry of the same run restarts its status view; a new run replaces it.
  const [generation, setGeneration] = useState(0);
  const [retried, setRetried] = useState<RetryAck | null>(null);
  const [pending, setPending] = useState(false);
  const [lastBody, setLastBody] = useState<ManualRunBody>(RUN_BODY);
  const [pathsInput, setPathsInput] = useState('');
  const [extended, setExtended] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [accepted, setAccepted] = useState<RunAck | null>(null);
  const activeId = runId ?? openRunId;
  // The server decides; this only keeps a viewer from offering an action it will refuse.
  // An archived project takes no new run (cancelling one already running stays possible).
  const archived = project.archived_at != null;
  const canRun = project.can_run && !archived;
  const canTest = project.analysis?.run_build_scripts === true && setup?.available.build_scripts?.available !== false;
  const canExtend = project.analysis?.send_source_to_model !== false && setup?.available.model_review?.available !== false;
  const requested = requestedRunScope(pathsInput);
  const scope: ManualRunBody['scope'] | null = requested && (extended && canExtend ? { ...requested, review_coverage: 'extended' } : requested);
  const retrying = error !== null && JSON.stringify(scope) === JSON.stringify(lastBody.scope) && idempotency.pending(userId, project.id, lastBody);
  const scoped = scope?.kind === 'paths' ? scope.paths.length : null;
  // The staged analysis takes hours, so its button first shows what it does and what it could not do
  // as things stand; a second one starts it.
  const [stagedOpen, setStagedOpen] = useState(false);
  const stagedId = useId();
  const stagedToggle = useRef<HTMLButtonElement>(null);
  const stagedStart = useRef<HTMLButtonElement>(null);
  useEffect(() => { if (stagedOpen) stagedStart.current?.focus(); }, [stagedOpen]);
  const closeStaged = () => { setStagedOpen(false); stagedToggle.current?.focus(); };

  async function start(profile: ManualRunBody['profile']) {
    if (pending || !canRun || !scope || (profile === TEST_RUN_BODY.profile && !canTest)) return;
    const body = { ...RUN_BODY, profile, scope };
    setLastBody(body);
    setPending(true);
    setError(null);
    // The key is created once per (user, project, body) and reused until the server accepts it,
    // so retrying after a lost response returns the same run instead of creating another.
    const key = idempotency.keyFor(userId, project.id, body);
    try {
      const ack = await api.createRun(project.id, key, body);
      idempotency.complete(userId, project.id, body);
      setAccepted(ack);
      setStagedOpen(false);
      setRunId(ack.id);
      onOpenRun?.(ack.id);
      onRunChange?.();
    } catch (e) {
      setError(describeError(e));
      // A 403 means the caller's role changed: re-read the project so the controls follow it.
      if (e instanceof ApiError && e.status === 403) onRunChange?.();
    } finally {
      setPending(false);
    }
  }

  const settings = <details className="disclosure">
      <summary>{t.runs.settings}</summary>
      <ul className="plain small"><li>{t.runs.profile}</li><li>{t.runs.policy}</li></ul>
      {canRun && <RunScopeField value={pathsInput} onChange={setPathsInput} scope={scope} kind={project.source.kind} disabled={pending} />}
      {canRun && canExtend && <>
        <label><input type="checkbox" checked={extended} disabled={pending} onChange={e => setExtended(e.target.checked)}
          aria-describedby="run-extended-note" /> {t.runs.extendedReview}</label>
        <p id="run-extended-note" className="small">{t.runs.extendedReviewNote}</p>
      </>}
    </details>;
  const startButtons = <div className="actions">
    <button type="button" className={activeId ? undefined : 'primary'} onClick={() => start(RUN_BODY.profile)} disabled={pending || !canRun || !scope} aria-busy={pending && lastBody.profile === RUN_BODY.profile} aria-describedby={canRun ? undefined : 'run-not-allowed'}>
          {pending && lastBody.profile === RUN_BODY.profile ? t.runs.starting : scoped ? t.runs.pathScope.start(scoped) : t.runs.start}
        </button>
        {canRun && canTest && <button type="button" onClick={() => start(TEST_RUN_BODY.profile)} disabled={pending || !scope} aria-busy={pending && lastBody.profile === TEST_RUN_BODY.profile}>
          {pending && lastBody.profile === TEST_RUN_BODY.profile ? t.runs.starting : scoped ? t.runs.pathScope.startTests(scoped) : t.runs.startWithTests}
        </button>}
        {canRun && <button type="button" ref={stagedToggle} aria-expanded={stagedOpen} aria-controls={stagedId} onClick={() => setStagedOpen(v => !v)} disabled={pending || !scope}>{analysisStagesKo.choice.staged}</button>}
      </div>;
  const staging = pending && lastBody.profile === STAGED_RUN_BODY.profile;
  const stagedPanel = canRun && <div id={stagedId} role="group" aria-labelledby={`${stagedId}-title`} className="staged-start" hidden={!stagedOpen}>
    <h3 id={`${stagedId}-title`}>{analysisStagesKo.choice.staged}</h3>
    <StagedNote id={`${stagedId}-note`} analysis={project.analysis ?? null} setup={setup} projectId={project.id} canManage={project.can_manage} isAdmin={isAdmin} />
    <div className="actions">
      <button type="button" ref={stagedStart} className="primary" onClick={() => start(STAGED_RUN_BODY.profile)} disabled={pending || !scope} aria-busy={staging} aria-describedby={`${stagedId}-note`}>
        {staging ? t.runs.starting : scoped ? analysisStagesKo.choice.startScoped(scoped) : analysisStagesKo.choice.start}</button>
      <button type="button" onClick={closeStaged}>{analysisStagesKo.choice.close}</button>
    </div>
  </div>;
  return <section className={runScreen ? 'section run-panel run-only' : 'section run-panel'} aria-labelledby="run-title">
    {actionsTarget && createPortal(startButtons, actionsTarget)}
    <div className="run-head">
      <h2 id="run-title" className={runScreen ? 'visually-hidden' : undefined}>{t.runs.title}</h2>
      {actionsTarget === undefined && startButtons}
    </div>
    {stagedPanel}
    {!canRun && <p id="run-not-allowed" className="small">{archived
      ? `${t.projectManage.archivedNoRun} ${project.can_manage ? t.projectManage.archivedUnarchiveHint : t.projectManage.archivedAskManager}`
      : t.accounts.runNotAllowed(roleLabel(project.role))}</p>}
    {settingsTarget ? createPortal(settings, settingsTarget) : settingsTarget === undefined && settings}
    {error && <><ErrorNote error={error} />{retrying && <p className="small">{t.runs.retryNote}</p>}</>}
    {accepted && <p role="status">{t.runs.accepted(shorten(accepted.id, 12))}</p>}
    {retried && <p role="status">{'attempt_id' in retried ? t.runs.recovered(retried.retry) : t.runs.retried(retried.retry)}</p>}
    {activeId && <RunStatus key={`${activeId}:${generation}`} api={api} runId={activeId} project={project} setup={setup} canRun={project.can_run} canStart={canRun} isAdmin={isAdmin} baseline={baseline} onBaseline={onBaseline}
      finding={finding?.runId === activeId ? finding.id : null} findingHref={findingHref} comparison={comparisonRunId === activeId}
      claimReportLanding={runId === null ? claimReportLanding : undefined} onRunTime={onRunTime}
      placeholder={accepted?.id === activeId ? accepted : retried?.id === activeId ? retried : null} onRunChange={onRunChange}
      onRetried={ack => { setRetried(ack); setAccepted(null); setRunId(ack.id); setGeneration(n => n + 1); onOpenRun?.(ack.id); onRunChange?.(); }} />}
  </section>;
}

// canRun: the role may act on runs (cancel, recover); canStart: it may also start one (not archived).
type StatusProps = {
  api: Api; runId: string; project: Project; setup: Setup | null; canRun: boolean; canStart: boolean; isAdmin: boolean; baseline: string | null; placeholder: RunAck | null;
  onBaseline?: (baseline: string | null) => void;
  finding: string | null; findingHref?: (runId: string, findingId: string) => string; comparison?: boolean;
  onRunChange?: () => void; onRetried: (ack: RetryAck) => void; claimReportLanding?: (runId: string) => boolean;
  onRunTime?: (runId: string, requestedAt: string) => void;
};

// Finished runs that a retry can improve: a failure, a partial result, a cancellation. A skipped
// run's retry is a new manual run that analyses even though the inputs are the same.
const RETRYABLE = new Set(['failed', 'partial', 'cancelled', 'skipped']);

// A run of another project (an edited address) is not shown as this project's: once the
// server's answer names another project, the reading part unmounts (its polling stops) and only
// the notice stays. Nothing of that run reaches the page title.
function RunStatus(props: StatusProps) {
  const [foreign, setForeign] = useState<string | null>(null);
  if (foreign === props.runId) return <p role="alert" className="notice">{t.projectManage.runNotInProject}</p>;
  return <RunStatusBody {...props} onForeign={() => setForeign(props.runId)} />;
}

function RunStatusBody({ api, runId, project, setup, canRun, canStart, isAdmin, baseline, onBaseline, finding, findingHref, comparison = false, placeholder, onRunChange, onRetried, claimReportLanding, onForeign, onRunTime }: StatusProps & { onForeign: () => void }) {
  const { run, viewAt, ackPending, error, stopped, hidden, confirmedAt, mode, applyAck, refresh } = useRunPolling(api, runId);
  const foreign = run !== null && run.project_id !== project.id;
  useEffect(() => { if (foreign) onForeign(); }, [foreign]); // eslint-disable-line react-hooks/exhaustive-deps
  const requestedAt = !foreign ? run?.created_at : undefined;
  useEffect(() => { if (requestedAt) onRunTime?.(runId, requestedAt); }, [runId, requestedAt]); // eslint-disable-line react-hooks/exhaustive-deps
  const runVersion = run?.version;
  useEffect(() => { if (runVersion !== undefined && !foreign) onRunChange?.(); }, [runVersion]); // eslint-disable-line react-hooks/exhaustive-deps
  const status = run?.status ?? placeholder?.status ?? null;
  const version = run?.version ?? placeholder?.version ?? null;
  const terminal = status !== null && isTerminalRun(status);
  // A run that waits only for its cleanup confirmation may already have its report (A140): it is
  // shown as for a finished run, below the confirmation question.
  const reportShown = (terminal || status === 'recovery_required') && !!run?.reportRevision;
  // The tab title follows the run: "분석 중 42% · project · CODEYE". The percent is shown only
  // while a node works on the run (a run that waits, or waits for a person, has none to show).
  const percent = run?.progress.estimated_percent ?? null;
  const name = project.name;
  const working = status !== null && isWorking(status) && status !== 'cancel_requested' && status !== 'cancelling';
  useEffect(() => {
    if (status === null || foreign) return;
    const label = runStatusLabel(status) + (working && percent !== null ? ` ${Math.floor(percent)}%` : '');
    document.title = t.pageTitle(name === '' ? label : `${label} · ${name}`);
  }, [status, working, percent, name, foreign]);
  // The live region speaks only for a change after the first view: a run opened after it finished
  // long ago is not announced at load.
  const spoken = useRef<string | null>(null);
  const [announced, setAnnounced] = useState('');
  const sayNow = run === null ? null : announcement(run);
  useEffect(() => {
    if (sayNow === null) return;
    if (spoken.current !== null && spoken.current !== sayNow) setAnnounced(sayNow);
    spoken.current = sayNow;
  }, [sayNow]);
  const sentenceId = useId();
  const stageDetails = useRef<HTMLDivElement>(null);
  const [stagesOpen, setStagesOpen] = useState(false);
  const [focusStages, setFocusStages] = useState(0);
  // The link in the headline opens the stage list (closed once a report exists) and moves focus there.
  useEffect(() => {
    if (focusStages === 0) return;
    const heading = stageDetails.current?.querySelector<HTMLElement>('h4');
    if (!heading) return;
    heading.tabIndex = -1;
    heading.focus();
    heading.scrollIntoView?.({ block: 'start' });
  }, [focusStages]);
  if (foreign) return <p role="alert" className="notice">{t.projectManage.runNotInProject}</p>;
  // This page has heard from the server lately: only then can "no new progress" be said of the run.
  const fresh = error === null && !hidden && mode !== 'paused' && !stopped && !ackPending;
  const showStages = () => { setStagesOpen(true); setFocusStages(n => n + 1); };
  const cancelling = status === 'cancel_requested' || status === 'cancelling';
  // A finished run whose report is shown is one compact row; the report starts right below it.
  const compact = terminal && run?.reportRevision !== undefined;
  return <div className={compact ? 'run run-compact' : 'run'} aria-labelledby="run-current">
    <h3 id="run-current" data-screen-heading={`run:${project.id}:${runId}`}>{t.runs.current}</h3>
    <div className="run-status">
      {/* Read out when the status or the stage changes, never for each tick of a count or a clock. */}
      <div role="status" aria-live="polite" aria-atomic="true">
        {status === null
          ? <p>{t.projects.loading}</p>
          : <p className={`badge ${isKnownRunStatus(status) ? `s-${status}` : 's-unknown'}`}><span aria-hidden="true">{isKnownRunStatus(status) ? t.runStatusIcons[status] : t.runStatusUnknownIcon}</span><strong>{runStatusLabel(status)}</strong></p>}
        {status !== null && <span className="visually-hidden">{announced}</span>}
      </div>
      <p className="update-note">
        <span>{terminal ? t.runs.terminalNote : hidden && mode !== 'paused' ? t.runs.pollingHidden : stopped ? t.runs.pollStopped : updateText(mode)}</span>
        {/* How to read this screen (the queue, the estimate, a quiet stage) is in the guide, not on it. */}
        {' · '}<a className="help-link" href={t.help.run} target="_blank" rel="noopener noreferrer">{t.help.label}</a>
      </p>
    </div>
    {run && <RunStatusLine run={run} viewAt={viewAt} fresh={fresh} confirmedAt={confirmedAt} id={sentenceId} canCancel={canRun} isAdmin={isAdmin} onShowStages={showStages} />}
    {status !== null && <CancelFlow status={status} />}
    {status !== null && !isKnownRunStatus(status) && <p className="notice">{t.runs.statusUnknownNote} <code>{shorten(status, 40)}</code></p>}
    {run?.pull_request && <PullRequestPanel api={api} runId={runId} pr={run.pull_request} hasReport={!!run.reportRevision} staged={isStagedProgress(run.progress.stages?.stages ?? [])} />}
    <div className="actions">
      {(!terminal || (run?.snapshot_id && !run.reportRevision)) && <button type="button" onClick={refresh}>{t.runs.refresh}</button>}
      {terminal && status !== null && RETRYABLE.has(status) && (canStart
        ? <RetryControl api={api} runId={runId} onRetried={onRetried} />
        : !canRun && <p className="small">{rp.who.retry}</p>)}
      {cancelling && canStart && <>
        <button type="button" disabled aria-describedby={`${sentenceId}-retry-wait`}>{t.runs.retry}</button>
        <span id={`${sentenceId}-retry-wait`} className="small">{rp.cancelFlow.retryButtonWait}</span>
      </>}
      {status === 'recovery_required' && (canRun
        ? <RecoverControl api={api} runId={runId} run={run} archived={project.archived_at != null} onRetried={onRetried} />
        : <>{run && <RecoveryWhy run={run} />}<p className="small">{rp.who.recover}</p></>)}
      {status !== null && status !== 'recovery_required' && !terminal && (canRun
        ? <CancelControl api={api} runId={runId} status={status} onAck={applyAck} onForbidden={onRunChange} />
        : <p className="small">{t.accounts.cancelNotAllowed}</p>)}
    </div>
    {run && (terminal && run.reportRevision
      ? <details className="disclosure" open={stagesOpen} onToggle={e => setStagesOpen(e.currentTarget.open)}><summary>{t.stages.title}<StageDigest run={run} /></summary><div ref={stageDetails} className="run-body"><RunDetails run={run} sentenceId={sentenceId} confirmedAt={confirmedAt} /></div></details>
      : <div ref={stageDetails} className="run-body"><RunDetails run={run} sentenceId={sentenceId} confirmedAt={confirmedAt} /></div>)}
    {!run && <dl><dt>{t.runs.id}</dt><dd><code>{runId}</code></dd>{version !== null && <><dt>{t.runs.version}</dt><dd>{version}</dd></>}</dl>}
    {error !== null && <p role="alert" className="error">{stopped ? t.runs.pollStopped : t.runs.pollError} {describeError(error).message}{confirmedAt && <small> {t.stages.lastConfirmed(formatClock(confirmedAt))}</small>}</p>}
    {run?.operator_recoveries && run.operator_recoveries.length > 0 && <OperatorRecoveries items={run.operator_recoveries} />}
    {run?.raw_evidence_removed_at && <p className="notice" role="note">{t.runs.rawEvidenceRemoved(formatInstant(run.raw_evidence_removed_at))}</p>}
    {finding && run && !foreign && !reportShown && <p role="note" className="notice">{terminal ? fa.noReport : fa.noReportYet}</p>}
    {/* The report comes after the run's actions (retry, cancel), which stay near its state. */}
    {reportShown && onBaseline && <BaselinePicker api={api} projectId={project.id} runId={runId} baseline={baseline} onChange={onBaseline} />}
    {reportShown && run && <div className="run-report"><Suspense fallback={<p role="status" className="report-loading">{reportKo.loading}</p>}><ReportPanel key={runId} api={api} runID={runId} baseline={baseline}
      finding={finding} findingHref={findingHref && (id => findingHref(runId, id))} comparison={comparison}
      claimReportLanding={run.project_id === project.id ? claimReportLanding : undefined}
      extra={report => <ImproveHints api={api} project={project} hints={improvementHints(report.sections?.gaps ?? [], setup, project, report.sections?.codeReview.ledger ?? null, report.sections?.environment.dependencies ?? [])} runId={runId} canRun={canStart && terminal} operator={operatorHints(setup)} onRetried={onRetried} />} /></Suspense></div>}
  </div>;
}

// The stages that did not end in success, named beside the closed stage list: a limit or a failure
// stays visible without opening it. The report of a staged analysis lists its stages itself, right
// below.
function StageDigest({ run }: { run: RunView }) {
  const all = run.progress.stages?.detail === 'recorded' ? run.progress.stages.stages : [];
  const stages = all.filter(x => x.state !== 'succeeded' && x.state !== 'no_tasks');
  if (stages.length === 0 || isStagedProgress(all)) return null;
  return <span className="stage-digest">{stages.map(x => <span key={x.key} className={`stage-chip st-${x.state}`}>{stageName(x.key)} {stageStateText(x.state)}</span>)}</span>;
}

// How the panel is kept up to date. polling keeps the wording used without a stream.
function updateText(mode: StreamMode): string {
  switch (mode) {
    case 'connecting': return t.runs.streamConnecting;
    case 'live': return t.runs.streamLive;
    case 'fallback': return t.runs.streamFallback;
    case 'paused': return t.runs.streamPaused;
    default: return t.runs.polling;
  }
}

function triggerText(trigger: RunTrigger): string {
  if (trigger.kind === 'manual') return t.runs.triggerManual;
  if (trigger.kind === 'github_webhook') return t.runs.triggerGitHubWebhook;
  if (trigger.kind === 'schedule' && trigger.scheduled_for) return t.runs.triggerSchedule(formatInstant(trigger.scheduled_for));
  return t.runs.triggerUnknown(shorten(trigger.kind, 40));
}

// The weighted plan behind the percentage and why its denominator changed. Servers without a stream
// send none of it: nothing is shown rather than a guess.
function PlanDetails({ p }: { p: RunProgress }) {
  const staged = isStagedProgress(p.stages?.stages ?? []);
  if (p.planned_weight === undefined && p.plan_changes === undefined) return null;
  const basis = p.weight_basis ?? null;
  const changes = p.plan_changes ?? [];
  return <>
    <dt>{t.runs.plan}</dt>
    <dd>
      {p.plan_revision === null || p.planned_weight == null
        ? t.runs.planPending
        : <>{t.runs.planValue(p.plan_revision, p.finished_weight ?? 0, p.planned_weight)}
          {basis !== null && <span className="small"> {Object.hasOwn(t.runs.weightBasis, basis) ? t.runs.weightBasis[basis] : t.runs.weightBasisUnknown(shorten(basis, 40))}</span>}</>}
      {changes.length > 0 && <details>
        <summary>{t.runs.planChanges}</summary>
        <ul className="plain small">{changes.map(c => <li key={c.revision}>
          {c.reason === 'task_added'
            ? t.runs.planChange(c.revision, c.stage === null ? t.runs.planChangeNoStage : stageName(c.stage, staged), c.weight, c.planned_weight)
            : t.runs.planChangeUnknown(c.revision, shorten(c.reason, 40))}
          {c.recorded_at && <> ({formatInstant(c.recorded_at)})</>}
        </li>)}</ul>
      </details>}
    </dd>
  </>;
}

// The run at a glance (the bar with its estimate, the verdict), the stages, then the identifiers,
// times and the plan behind the percentage in a disclosure. The status sentence above the bar is
// the bar's text alternative.
function RunDetails({ run, sentenceId, confirmedAt }: { run: RunView; sentenceId: string; confirmedAt: Date | null }) {
  const p = run.progress;
  const d = rp.details;
  const stages = p.stages;
  // The estimate belongs to a run that is being worked on: not to a finished one, one being
  // stopped, or one whose node the service could not confirm stopped.
  const showBar = !isTerminalRun(run.status) && run.status !== 'recovery_required' && run.status !== 'cancel_requested' && run.status !== 'cancelling';
  return <>
    <div className="run-progress">
      {showBar && <div className="bar">
        {p.estimated_percent === null
          ? <span className="small">{t.runs.percent}: {t.runs.percentUnknown}</span>
          : <><progress max={100} value={p.estimated_percent} aria-labelledby={sentenceId} /> <span className="figure-wrap" title={rp.estimateNote}><span className="figure">{p.estimated_percent}%</span> <span className="small">{rp.estimate}</span></span></>}
      </div>}
      {run.quality_verdict !== null && <p className="run-facts">
        <span><span className="visually-hidden">{t.runs.verdict} </span><strong>{Object.hasOwn(t.runs.verdictLabels, run.quality_verdict) ? t.runs.verdictLabels[run.quality_verdict] : t.runs.statusUnknown}</strong></span>
      </p>}
    </div>
    <StageList summary={stages} runStatus={run.status} confirmedAt={null} showTimes={false} />
    <details className="disclosure">
      <summary>{t.runs.details}</summary>
      <dl>
        <dt>{t.runs.id}</dt><dd><code>{run.id}</code></dd>
        <dt>{d.statusCode}</dt><dd><code>{shorten(run.status, 40)}</code></dd>
        <dt>{t.runs.version}</dt><dd>{run.version}</dd>
        {run.trigger && <><dt>{t.runs.trigger}</dt><dd>{triggerText(run.trigger)}</dd></>}
        {run.created_at && <><dt>{d.requestedAt}</dt><dd>{formatInstant(run.created_at)}</dd></>}
        {run.started_at && <><dt>{d.startedAt}</dt><dd>{formatInstant(run.started_at)}</dd></>}
        {run.finished_at && <><dt>{d.finishedAt}</dt><dd>{formatInstant(run.finished_at)}</dd></>}
        {stages?.last_event_at && <><dt>{d.lastRecord}</dt><dd>{formatInstant(stages.last_event_at)}</dd></>}
        {stages?.checked_at && <><dt>{d.checkedAt}</dt><dd>{formatInstant(stages.checked_at)}</dd></>}
        {confirmedAt && <><dt>{d.lastAnswer}</dt><dd>{formatClock(confirmedAt)}</dd></>}
        <dt>{t.runs.tasks}</dt><dd>{t.runs.tasksValue(p.completed_tasks, p.total_tasks)}</dd>
        <dt>{t.runs.snapshot}</dt><dd>{run.snapshot_id ? <code>{run.snapshot_id}</code> : t.runs.snapshotNone}</dd>
        {run.source_credential && <><dt>{t.runs.sourceCredential}</dt>
          <dd>{Object.hasOwn(t.runs.sourceCredentials, run.source_credential.kind) ? t.runs.sourceCredentials[run.source_credential.kind] : shorten(run.source_credential.kind, 40)} · <code>{run.source_credential.host}</code></dd></>}
        {showBar && <><dt>{t.runs.percent}</dt>
        <dd>{p.estimated_percent === null ? t.runs.percentUnknown : `${p.estimated_percent}%`}
          {p.planned_weight !== undefined && <p className="small">{t.runs.percentNote}</p>}</dd></>}
        <PlanDetails p={p} />
      </dl>
    </details>
  </>;
}

function RetryControl({ api, runId, onRetried }: { api: Api; runId: string; onRetried: (ack: RetryAck) => void }) {
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  async function send() {
    setSending(true);
    setError(null);
    try {
      onRetried(await api.retryRun(runId));
    } catch (e) {
      setError(describeError(e));
      setSending(false);
    }
  }
  return <>
    <button type="button" className="primary" onClick={send} disabled={sending} aria-busy={sending}>{sending ? t.runs.retrying : t.runs.retry}</button>
    {error && <ErrorNote error={error} />}
  </>;
}

// The operator's recovery confirmations of this run and what the node that ran each attempt
// answered, as GET /runs/{id} returned them. The node's identity is shown only when the server
// included it (administrators); nothing here asks for it.
export function OperatorRecoveries({ items }: { items: OperatorRecovery[] }) {
  const k = rp.operatorRecoveries;
  const id = useId();
  const stateText = (o: OperatorRecovery) => o.node_state === 'recovery_processes_alive' ? k.processesAlive(o.processes_alive)
    : Object.hasOwn(k.states, o.node_state) ? k.states[o.node_state] : k.stateUnknown(shorten(o.node_state, 40));
  return <div className="notice" role="note" aria-labelledby={id}>
    <p id={id}><strong>{k.title}</strong></p>
    <p className="small">{k.intro}</p>
    <ul className="plain">{items.map(o => <li key={o.attempt_id} data-node-state={o.node_state}>
      <p>{stateText(o)}{o.node_code !== null && <span className="small"> {k.code(shorten(o.node_code, 60))}</span>}</p>
      {o.node_state === 'acknowledged' && o.verification !== null && <p className="small">{Object.hasOwn(k.verifications, o.verification) ? k.verifications[o.verification] : k.verificationUnknown(shorten(o.verification, 60))}</p>}
      <p className="small">
        {k.confirmed(formatInstant(o.confirmed_at))}
        {o.answered_at !== null && <> · {k.answered(formatInstant(o.answered_at))}</>}
        {' · '}{k.attempt} <code>{o.attempt_id}</code>
        {o.node_id !== undefined && <span data-node=""> · {k.node(o.node_name ?? o.node_id)}{o.node_name != null && <> (<code>{o.node_id}</code>)</>}</span>}
        {o.lease_epoch !== undefined && <span data-node=""> · {k.leaseEpoch(o.lease_epoch)}</span>}
      </p>
    </li>)}</ul>
  </div>;
}

// A recovery_required run: the service could not confirm that the work on the analysis machine
// stopped, so the user states it (an explicit check box) before the run is settled. The
// statement is audited. A run whose attempt finished with results (why.finish) then ends with its
// report; any other runs again. The question is put in plain words; the system's term stays in a
// disclosure.
function RecoverControl({ api, runId, run, archived, onRetried }: { api: Api; runId: string; run: RunView | null; archived: boolean; onRetried: (ack: RetryAck) => void }) {
  const [checked, setChecked] = useState(false);
  const why = recoveryExplanation(run);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [notQueued, setNotQueued] = useState(false);
  const k = rp.recovery;
  async function send() {
    setSending(true);
    setError(null);
    try {
      const ack = await api.recoverRun(runId);
      // finished: the same run, now ended with its report; the panel reloads it.
      if (ack.retry === 'not_queued') {
        setNotQueued(true);
        setSending(false);
        return;
      }
      onRetried(ack);
    } catch (e) {
      setError(describeError(e));
      setSending(false);
    }
  }
  if (notQueued) return <p role="status">{t.runs.recovered('not_queued')}</p>;
  return <div role="group" aria-labelledby={`recover-${runId}`} className="notice recover">
    <p id={`recover-${runId}`}><strong>{k.title}</strong></p>
    <RecoveryReason why={why} />
    <p>{k.meaning}</p>
    <p>{why.finish ? k.afterFinish : archived ? k.afterArchived : k.after}</p>
    <RecoveryTechnical why={why} />
    <label><input type="checkbox" checked={checked} onChange={e => setChecked(e.target.checked)} disabled={sending} /> {k.check}</label>
    <button type="button" className="primary" onClick={send} disabled={!checked || sending} aria-busy={sending}>{sending ? t.runs.recovering : archived || why.finish ? k.recordOnly : t.runs.recover}</button>
    {error && <ErrorNote error={error} />}
  </div>;
}

// What happened and why, in plain words: the cause, then each distinct reason the node gave.
function RecoveryReason({ why }: { why: RecoveryExplanation }) {
  const k = rp.recovery;
  const texts = [...new Set(why.notes.map(n => n.text))];
  return <>
    <p>{why.what}</p>
    {texts.length > 0 && <><p className="small">{k.why}</p><ul className="small" data-recovery-notes="">{texts.map(x => <li key={x}>{x}</li>)}</ul></>}
    {why.notesMissing && <p className="small">{k.noNotes}</p>}
  </>;
}

// The system's terms: the state, the cause and every note's code with its task.
function RecoveryTechnical({ why }: { why: RecoveryExplanation }) {
  const k = rp.recovery;
  return <details className="disclosure">
    <summary>{k.technical}</summary>
    <p className="small">{why.technical}</p>
    {why.notes.length > 0 && <ul className="small">{why.notes.map(n => <li key={`${n.task ?? ''}:${n.code}`}><code>{k.technicalNote(n.task, n.code)}</code></li>)}</ul>}
    <p className="small">{k.note}</p>
  </details>;
}

// For a viewer who may not confirm: what happened and why, without the question.
function RecoveryWhy({ run }: { run: RunView }) {
  const why = recoveryExplanation(run);
  return <div className="notice recover" role="note">
    <RecoveryReason why={why} />
    <RecoveryTechnical why={why} />
  </div>;
}

// "더 나은 결과를 얻으려면": what would fill the report's gaps. A project choice is turned on
// and the run retried in one step.
function ImproveHints({ api, project, hints, runId, canRun, operator, onRetried }: { api: Api; project: Project; hints: Hint[]; runId: string; canRun: boolean; operator: boolean; onRetried: (ack: RetryAck) => void }) {
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  if (hints.length === 0) return null;
  async function turnOn(key: keyof AnalysisChoices) {
    if (!project.analysis) return;
    setSending(true);
    setError(null);
    try {
      await api.setProjectAnalysis(project.id, { ...project.analysis, [key]: true });
      onRetried(await api.retryRun(runId));
    } catch (e) {
      setError(describeError(e));
      setSending(false);
    }
  }
  const i = t.improve;
  const action: Record<keyof AnalysisChoices, string> = { send_source_to_model: i.sendSourceAction, run_build_scripts: i.buildScriptsAction, fetch_dependencies: i.fetchDependenciesAction };
  // Hints the server operator acts on say what to do in words; the restart command is offered,
  // folded, only to an administrator (as on the tools screen).
  const command = operator && hints.some(h => hostSideHint(h.key));
  // A hint for the administrator carries the same lead-in; it is said once above those hints.
  const forAdmin = hints.filter(h => h.text.startsWith(i.askAdminLead));
  const own = hints.filter(h => !h.text.startsWith(i.askAdminLead));
  const item = (h: Hint, text: string) => <li key={h.key}>{text}
    {h.turnOn && (project.can_manage && canRun
      ? <> <button type="button" onClick={() => void turnOn(h.turnOn!)} disabled={sending} aria-busy={sending}>{sending ? i.sending : action[h.turnOn]}</button></>
      : <small> {i.needsManager}</small>)}
  </li>;
  // Closed, with the number of items in its summary: the hints are a follow-up, not the result.
  return <details className="notice improve" aria-labelledby={`improve-${runId}`}>
    <summary id={`improve-${runId}`}>{i.title} · {i.count(hints.length)}</summary>
    {own.length > 0 && <ul>{own.map(h => item(h, h.text))}</ul>}
    {forAdmin.length > 0 && <>
      <p className="small improve-lead">{i.askAdminLead.trim()}</p>
      <ul>{forAdmin.map(h => item(h, h.text.slice(i.askAdminLead.length)))}</ul>
    </>}
    {command && <details className="disclosure"><summary>{i.commandTitle}</summary><CopyText text={i.command} label={i.commandLabel} /></details>}
    {error && <ErrorNote error={error} />}
  </details>;
}

// The cancel request. Once it was made the run's status carries the flow (CancelFlow), so the
// button that no longer applies stays, disabled, with the reason beside it.
function CancelControl({ api, runId, status, onAck, onForbidden }: { api: Api; runId: string; status: string; onAck: (ack: RunAck) => void; onForbidden?: () => void }) {
  const [step, setStep] = useState<'idle' | 'confirm' | 'sending'>('idle');
  const [error, setError] = useState<ErrorText | null>(null);
  const why = useId();
  if (!canCancelRun(status)) {
    const asked = status === 'cancel_requested' || status === 'cancelling';
    return <>
      <button type="button" disabled aria-describedby={why}>{t.runs.cancel}</button>
      <span id={why} className="small">{asked ? rp.cancelFlow.cancelButtonDone : rp.cancelFlow.cancelButtonUnavailable}</span>
    </>;
  }
  async function send() {
    setStep('sending');
    setError(null);
    try {
      onAck(await api.cancelRun(runId));
      setStep('idle');
    } catch (e) {
      setError(describeError(e));
      setStep('confirm');
      if (e instanceof ApiError && e.status === 403) onForbidden?.();
    }
  }
  if (step === 'idle') return <button type="button" onClick={() => setStep('confirm')}>{t.runs.cancel}</button>;
  return <div role="group" aria-label={t.runs.cancel}>
    <p>{t.runs.cancelConfirm}</p>
    <button type="button" className="danger" onClick={send} disabled={step === 'sending'}>{step === 'sending' ? t.runs.cancelSending : t.runs.cancelYes}</button>
    <button type="button" onClick={() => setStep('idle')} disabled={step === 'sending'}>{t.runs.cancelNo}</button>
    {error && <ErrorNote error={error} />}
  </div>;
}

export type { Project };
