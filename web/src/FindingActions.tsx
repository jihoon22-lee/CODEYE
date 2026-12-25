import { createContext, useCallback, useContext, useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { ApiError, type Api } from './api';
import type { AnalysisReport, Finding } from './analysisReport';
import { copyText } from './clipboard';
import type { Comparison, FindingStatus } from './comparison';
import type { FindingIssueState } from './findingIssue';
import { describeError, formatInstant, type ErrorText } from './format';
import { ErrorNote } from './LoadState';
import { ReviewError, dispositionText, useFindingReview } from './HistoryView';
import { newKey } from './idempotency';
import { findingActionsKo as t, findingIssueKo as fi } from './locales/finding-actions-ko';
import { ko } from './locales/ko';
import type { ReportHistory } from './ReportParts';

// What the cards of one report share: the report, its comparison (current judgements), the
// finding the address names, the address of a finding and what to do after a judgement.
export type FindingActionsValue = {
  report: AnalysisReport;
  history?: ReportHistory;
  linked?: string | null;
  href?: FindingLinks['href'];
  // After a recorded judgement (with its announcement): the layout brings the finding back into
  // view once the comparison is re-read, wherever the new judgement puts it.
  onJudged?: (findingId: string, announcement: string) => void;
};
export const FindingActionsContext = createContext<FindingActionsValue | null>(null);

// focus: the finding the address names (opened, scrolled to and highlighted); href: the shareable
// address of a finding of this report, or of the same finding in the report of another run.
export type FindingLinks = { focus?: string | null; href?: (findingId: string, runId?: string) => string };
export const useFindingHref = () => useContext(FindingActionsContext)?.href;

// After a judgement the finding may move (to the judged fold, out of the hidden filter): once the
// comparison is read again the layout reveals it where it now is. The layout's live region is the
// one announcement of what was recorded (the card may have moved by then).
export function useJudgedFinding(history: ReportHistory | undefined, reveal: (findingId: string) => void) {
  const [judged, setJudged] = useState<{ id: string; before: ReportHistory['load'] | undefined }>();
  const [announcement, setAnnouncement] = useState('');
  const load = history?.load;
  useEffect(() => {
    if (!judged || load === judged.before || load?.state === 'loading') return;
    setJudged(undefined);
    // A failed re-read drops the request: a later retry must not move the page unasked.
    if (load?.state === 'ready') reveal(judged.id);
  }, [judged, load]); // eslint-disable-line react-hooks/exhaustive-deps
  const onJudged = useCallback((id: string, text: string) => {
    setJudged({ id, before: load });
    setAnnouncement(text);
  }, [load]);
  return { onJudged, announcement };
}

// What a reader does to move the page by hand.
const READER_INPUT = ['wheel', 'touchmove', 'keydown', 'pointerdown'] as const;

// Landing on the finding the address names is done again once the comparison is read: its
// badges and judgements change the page above the finding and may move it to another fold. The
// returned check says whether to land: always for a finding not yet landed on, and for a repeat
// only while the reader has not scrolled, pressed a key or touched the page since. Call it before
// the landing effect so a new address starts unmoved.
export function useLandingGate(focus: string | null | undefined): () => boolean {
  const landed = useRef<string | null>(null);
  const moved = useRef(false);
  useEffect(() => {
    moved.current = false;
    if (!focus) return;
    const note = () => { moved.current = true; };
    for (const type of READER_INPUT) window.addEventListener(type, note, { capture: true, passive: true });
    return () => { for (const type of READER_INPUT) window.removeEventListener(type, note, { capture: true }); };
  }, [focus]);
  return useCallback(() => {
    if (landed.current === focus && moved.current) return false;
    landed.current = focus ?? null;
    return true;
  }, [focus]);
}

// The finding the address names, for its highlight.
export function useLinkedFinding(id: string): boolean {
  const context = useContext(FindingActionsContext);
  return Boolean(context?.linked) && context?.linked === id;
}

// The quick judgements of a card. "open" (reopen) is offered only when the finding is not open.
const CHOICES = ['false_positive', 'accepted_risk', 'fixed_by_user', 'open'] as const;

// The actions on one finding, where the reader reads it: this revision's judgement next to the
// project's current one, the quick judgement, the finding's link, the fix request and the GitHub
// issue. The judgement goes through the review API; the report's counts are never recomputed
// here. The fix request and the issue text are built by the server (one builder for both).
export function FindingActions({ f }: { f: Finding }) {
  const context = useContext(FindingActionsContext);
  const [copied, setCopied] = useState<{ what: 'link' | 'request'; ok: boolean } | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const preview = useRef<HTMLPreElement>(null);
  const request = useFixRequest(context, f);
  const read = request.read;
  useEffect(() => {
    if (copied?.ok !== true) return;
    const id = setTimeout(() => setCopied(null), 4000);
    return () => clearTimeout(id);
  }, [copied]);
  useEffect(() => {
    if (previewOpen) void read();
  }, [previewOpen, read]);
  if (!context) return null;
  const { report, history, href } = context;
  const load = history?.load;
  const comparison = load?.state === 'ready' ? load.value : null;
  const status = comparison?.findings.find(s => s.findingID === f.id);
  const title = f.displayTitle ?? f.title;
  const link = href?.(f.id);
  // Nothing is left to ask a fix of a fixed problem for.
  const asks = f.problem?.verdict !== 'fixed' ? history : undefined;

  // Without a clipboard the text stays on screen to select: the opened preview, or the link itself.
  async function copy(what: 'link' | 'request') {
    setCopied(null);
    const text = what === 'link' ? link : await read();
    if (text === undefined || text === null) return;
    const ok = await copyText(text);
    if (!ok && what === 'request') {
      setPreviewOpen(true);
      requestAnimationFrame(() => preview.current?.focus());
    }
    setCopied({ what, ok });
  }

  return (
    <div className="finding-actions" role="group" aria-label={t.group(title)}>
      <dl className="finding-judgement">
        <div>
          <dt>{t.atPublication(report.revision)}</dt>
          <dd>{dispositionText(f.disposition)}</dd>
        </div>
        <div>
          <dt>{t.current}</dt>
          <dd>
            {!load ? '—'
              : load.state === 'loading' ? t.currentLoading
              : load.state === 'failed' ? t.currentFailed
              : status ? dispositionText(status.current) : t.currentMissing}
          </dd>
        </div>
      </dl>
      {status && status.current !== f.disposition && <p className="small" role="note">{t.differs}</p>}
      {comparison && status && history && <QuickJudgement f={f} title={title} comparison={comparison} status={status} history={history} onJudged={context.onJudged} />}
      <div className="finding-action-buttons" role="group" aria-label={t.share}>
        {link && <button type="button" className="btn btn-sm btn-ghost-primary" aria-label={t.copyLinkLabel(title)} onClick={() => void copy('link')}>{t.copyLink}</button>}
        {/* Read as the pointer or the focus reaches the button, so the click usually writes the
            clipboard without waiting (a browser may refuse a write long after the click). */}
        {asks && <button type="button" className="btn btn-sm btn-ghost-primary" aria-label={t.copyRequestLabel(title)} aria-busy={request.state.loading}
          onPointerEnter={() => void read()} onFocus={() => void read()} onClick={() => void copy('request')}>{t.copyRequest}</button>}
      </div>
      <p role="status" className="small">{copied?.ok ? (copied.what === 'link' ? t.linkCopied : t.requestCopied) : request.state.loading ? t.requestLoading : ''}</p>
      {copied?.ok === false && <p role="alert" className="error">
        {copied.what === 'request' ? t.copyFailed : <>{t.linkCopyFailed} <code className="finding-link-text">{link}</code></>}
      </p>}
      {request.state.error && <ErrorNote error={{ ...request.state.error, message: `${t.requestFailed} ${request.state.error.message}` }} />}
      {asks && <details className="finding-request-preview" open={previewOpen} onToggle={e => setPreviewOpen(e.currentTarget.open)}>
        <summary>{t.requestPreview}</summary>
        {previewOpen && request.state.text !== undefined && <pre ref={preview} tabIndex={0} aria-label={t.requestPreview}>{request.state.text}</pre>}
      </details>}
      {history && <FindingIssueBlock api={history.api} runID={report.runID} revision={report.revision} findingID={f.id} title={title} onCreated={history.reload} />}
    </div>
  );
}

type FixRequestState = { current: string | null; text?: string; loading: boolean; error?: ErrorText };

// The fix request of the finding as the server builds it: read when first asked for (copied or
// previewed), kept for the current judgement it names and read again when that changes.
function useFixRequest(context: FindingActionsValue | null, f: Finding) {
  const load = context?.history?.load;
  const current = load?.state === 'ready' ? load.value.findings.find(s => s.findingID === f.id)?.current ?? null : null;
  const api = context?.history?.api;
  const runID = context?.report.runID;
  const revision = context?.report.revision;
  const [stored, setStored] = useState<FixRequestState>({ current, loading: false });
  const state: FixRequestState = stored.current === current ? stored : { current, loading: false };
  const inflight = useRef<{ current: string | null; text: Promise<string | null> } | null>(null);
  const known = state.text;
  const read = useCallback(async (): Promise<string | null> => {
    if (!api || !runID || revision === undefined) return null;
    if (known !== undefined) return known;
    if (inflight.current?.current === current) return inflight.current.text;
    setStored({ current, loading: true });
    const text = api.getFixRequest(runID, f.id, revision, current).then(
      value => { setStored({ current, text: value.body, loading: false }); return value.body; },
      (err: unknown) => { setStored({ current, loading: false, error: describeError(err) }); return null; },
    ).finally(() => { if (inflight.current?.text === text) inflight.current = null; });
    inflight.current = { current, text };
    return text;
  }, [api, runID, revision, f.id, current, known]);
  return { state, read };
}

type IssueLoad =
  | { state: 'loading' }
  | { state: 'failed'; error: ErrorText }
  | { state: 'ready'; value: FindingIssueState };

// The GitHub issue of the finding's identity: its number once made (from any run), else the
// reason none can be made, else the exact title and body to send, the code choice (off by
// default) and the one button that sends them. A retry after an unknown outcome resends the same
// Idempotency-Key, and the server also finds an issue a lost attempt made, so it is never made twice.
// onCreated re-reads the comparison once, so the report's collapsed rows show the new issue number.
function FindingIssueBlock({ api, runID, revision, findingID, title, onCreated }: { api: Api; runID: string; revision: number; findingID: string; title: string; onCreated?: () => void }) {
  const [includeCode, setIncludeCode] = useState(false);
  const [load, setLoad] = useState<IssueLoad>({ state: 'loading' });
  const [reads, setReads] = useState(0);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<{ text: ErrorText; unknownOutcome: boolean } | null>(null);
  const [done, setDone] = useState('');
  const key = useRef<{ includeCode: boolean; key: string } | null>(null);
  // Read when the fold is first opened, like the fix request: opening or searching a card asks
  // the server nothing.
  const [opened, setOpened] = useState(false);
  const id = useId();
  useEffect(() => {
    if (!opened) return;
    const controller = new AbortController();
    // A new code choice keeps the form on screen while its preview is read.
    setLoad(l => l.state === 'ready' && l.value.can_create ? l : { state: 'loading' });
    api.getFindingIssue(runID, findingID, revision, includeCode, controller.signal).then(
      value => setLoad({ state: 'ready', value }),
      (err: unknown) => { if (!controller.signal.aborted) setLoad({ state: 'failed', error: describeError(err) }); },
    );
    return () => controller.abort();
  }, [api, runID, findingID, revision, includeCode, reads, opened]);

  async function create() {
    if (pending) return;
    if (key.current?.includeCode !== includeCode) key.current = { includeCode, key: newKey() };
    setPending(true);
    setError(null);
    setDone('');
    try {
      const result = await api.createFindingIssue(runID, findingID, revision, includeCode, key.current.key);
      key.current = null;
      const n = result.issue.number;
      setDone(result.existing ? fi.already(n) : result.adopted ? fi.adopted(n) : fi.created(n));
      setLoad({ state: 'ready', value: { issue: result.issue, can_create: false, unavailable_reason: null, preview: null } });
      onCreated?.();
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && err.code === 'ISSUE_UNAVAILABLE') {
        // A definite refusal: nothing was made; the reason replaces the button.
        key.current = null;
        setLoad({ state: 'ready', value: { issue: null, can_create: false, unavailable_reason: err.reason ?? 'unavailable', preview: null } });
        return;
      }
      if (err instanceof ApiError && err.status === 409 && err.code === 'ISSUE_IN_PROGRESS') {
        setError({ text: { message: fi.inProgress, detail: null, requestId: err.requestId }, unknownOutcome: false });
        return;
      }
      // A lost answer or a GitHub failure: the next press resends the same key.
      const unknown = !(err instanceof ApiError) || err.kind === 'network' || err.retryable;
      if (!unknown) key.current = null;
      setError({ text: describeError(err), unknownOutcome: unknown });
    } finally {
      setPending(false);
    }
  }

  let body: ReactNode;
  if (load.state === 'loading') body = <p className="small">{fi.loading}</p>;
  else if (load.state === 'failed') body = <div className="finding-action-buttons">
    <span className="small">{fi.loadFailed} {load.error.message}</span>
    <button type="button" className="btn btn-sm" onClick={() => setReads(n => n + 1)}>{fi.retry}</button>
  </div>;
  else if (load.value.issue) {
    const issue = load.value.issue;
    body = <>
      <p className="finding-issue-link">
        <a href={issue.url} target="_blank" rel="noopener noreferrer" aria-label={fi.existingLabel(issue.number, issue.repository)}>{fi.existing(issue.number)}</a>
        {' '}<span className="small">{issue.repository}</span>
      </p>
      <p className="small">{fi.createdBy(issue.created_by, formatInstant(issue.created_at))}{issue.run_id !== runID || issue.finding_id !== findingID ? ` ${fi.otherRun}` : ''} {fi.sentWithCode(issue.include_code)}</p>
    </>;
  } else if (!load.value.can_create || !load.value.preview) {
    const reason = load.value.unavailable_reason;
    const permission = load.value.github_permission;
    // A permission GitHub reported missing: the fact, and where it is granted.
    const missing = permission?.state === 'missing' ? permission : null;
    body = <>
      <p className="small">{reason && Object.hasOwn(fi.reasons, reason) ? fi.reasons[reason] : fi.unavailable}</p>
      {missing && <p className="small" data-permission-reason={missing.reason}>
        {Object.hasOwn(fi.permissionFact, missing.reason) ? `${fi.permissionFact[missing.reason]} ` : ''}
        {reason === 'issue_write_forbidden' ? `${fi.permissionWhere} ` : ''}
        {fi.permissionCheckedAt(formatInstant(missing.checked_at))}
      </p>}
    </>;
  } else {
    const p = load.value.preview;
    const stale = p.include_code !== includeCode;
    const permission = load.value.github_permission;
    body = <>
      <p className="small">{fi.target(p.repository)} {fi.account}</p>
      {permission?.state === 'unknown' && <p className="small" role="note">{fi.permissionUnknown}</p>}
      {permission?.state === 'not_checked' && <p className="small" role="note">{fi.permissionNotChecked}</p>}
      <label className="finding-issue-choice">
        <input type="checkbox" checked={includeCode} disabled={pending} onChange={e => setIncludeCode(e.target.checked)} aria-describedby={id + '-code'} />
        {' '}{fi.includeCode}
      </label>
      <p className="small" id={id + '-code'}>{fi.includeCodeHint}</p>
      <section className="finding-issue-preview" aria-label={fi.previewLabel} aria-busy={stale}>
        {stale ? <p className="small">{fi.previewLoading}</p> : <>
          <p className="small"><strong>{fi.previewTitle}</strong> {p.title}</p>
          <pre tabIndex={0} aria-label={`${fi.previewLabel}: ${fi.previewBody}`}>{p.body}</pre>
        </>}
      </section>
      <div className="finding-action-buttons">
        <button type="button" className="btn btn-sm primary" aria-label={fi.createLabel(title)} disabled={pending || stale} aria-busy={pending} onClick={() => void create()}>
          {pending ? fi.creating : fi.create}
        </button>
      </div>
    </>;
  }

  const made = load.state === 'ready' ? load.value.issue : null;
  return (
    <details className="finding-issue" onToggle={e => { if (e.currentTarget.open) setOpened(true); }}>
      <summary>{fi.fold}{made && <> · {fi.existing(made.number)}</>}</summary>
      <div className="finding-issue-body">
        {opened && body}
        {error && <>
          <ErrorNote error={error.text} />
          {error.unknownOutcome && <p className="small">{fi.retryNote}</p>}
        </>}
        <p role="status" className="small">{done}</p>
      </div>
    </details>
  );
}

function QuickJudgement({ f, title, comparison, status, history, onJudged }: {
  f: Finding; title: string; comparison: Comparison; status: FindingStatus; history: ReportHistory; onJudged?: FindingActionsValue['onJudged'];
}) {
  const [choice, setChoice] = useState<string | null>(null);
  const [reason, setReason] = useState('');
  const [saved, setSaved] = useState<string | null>(null);
  // The comparison a recorded judgement was made on: until the re-read replaces it the buttons
  // wait, so a quick second click is not sent with the old version (a needless 409).
  const [savedOn, setSavedOn] = useState<Comparison | null>(null);
  const refreshing = savedOn === comparison;
  const { record, pending, error, unknownOutcome } = useFindingReview(history.api, comparison, status, history.reload);
  const field = useRef<HTMLTextAreaElement>(null);
  const openers = useRef<Record<string, HTMLButtonElement | null>>({});
  const id = useId();
  useEffect(() => {
    if (choice) field.current?.focus();
  }, [choice]);
  if (!status.fingerprint) return <p className="small">{ko.history.noFingerprint}</p>;
  if (!comparison.canReview) return <p className="small">{ko.history.viewerNote}</p>;
  const offered = CHOICES.filter(c => c !== status.current && (c !== 'open' || status.current !== 'open'));
  const name = (c: string) => t.choices[c] ?? c;
  // The current judgement's expiry or path scope, which a quick judgement does not carry over.
  const r = status.review;
  const scoped = r !== null && !r.expired && (r.expiresAt !== null || r.pathPrefix !== null);
  // Closing without saving returns the focus to the button that opened the form.
  const close = () => {
    const opener = choice ? openers.current[choice] : null;
    setChoice(null);
    opener?.focus();
  };

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!choice) return;
    const written = reason.trim();
    const ok = await record({ disposition: choice, reason: written || t.defaultReason(name(choice)), expires_at: null, path_prefix: null });
    if (!ok) return;
    setSavedOn(comparison);
    setSaved(name(choice));
    setChoice(null);
    setReason('');
    onJudged?.(f.id, t.saved(name(choice)));
  }

  return (
    <>
      <div className="finding-action-buttons" role="group" aria-label={t.judgement}>
        {offered.map(c => (
          <button key={c} ref={el => { openers.current[c] = el; }} type="button" className="btn btn-sm" aria-label={t.choiceLabel(name(c), title)}
            aria-expanded={choice === c} aria-controls={id + '-form'} disabled={pending || refreshing} aria-busy={refreshing}
            onClick={() => { setSaved(null); setChoice(choice === c ? null : c); }}>
            {name(c)}
          </button>
        ))}
      </div>
      {choice && (
        <form id={id + '-form'} className="finding-quick-review" aria-label={t.form(name(choice))} onSubmit={submit} noValidate
          onKeyDown={e => { if (e.key === 'Escape' && !pending) { e.preventDefault(); close(); } }}>
          <label>
            {t.reason}
            <textarea ref={field} value={reason} onChange={e => setReason(e.target.value)} maxLength={2000} rows={2} aria-describedby={id + '-hint'} />
          </label>
          <p className="small" id={id + '-hint'}>{t.reasonHint}</p>
          {scoped && <p className="small" role="note">{t.replacesScope}</p>}
          <div className="finding-action-buttons">
            <button type="submit" className="primary" disabled={pending} aria-busy={pending}>{pending ? t.saving : t.save}</button>
            <button type="button" disabled={pending} onClick={close}>{t.cancel}</button>
          </div>
        </form>
      )}
      <ReviewError error={error} unknownOutcome={unknownOutcome} />
      {saved && <p className="small">{t.saved(saved)}</p>}
    </>
  );
}
