import { createContext, useCallback, useContext, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import type { AnalysisReport, Finding } from './analysisReport';
import { copyText } from './clipboard';
import type { Comparison, FindingStatus } from './comparison';
import { fixRequestText } from './fixRequest';
import { ReviewError, dispositionText, useFindingReview } from './HistoryView';
import { findingActionsKo as t } from './locales/finding-actions-ko';
import { ko } from './locales/ko';
import type { ReportHistory } from './ReportParts';

// What the cards of one report share: the report, its comparison (current judgements), the
// finding the address names, the address of a finding and what to do after a judgement.
export type FindingActionsValue = {
  report: AnalysisReport;
  history?: ReportHistory;
  linked?: string | null;
  href?: (findingId: string) => string;
  // After a recorded judgement (with its announcement): the layout brings the finding back into
  // view once the comparison is re-read, wherever the new judgement puts it.
  onJudged?: (findingId: string, announcement: string) => void;
};
export const FindingActionsContext = createContext<FindingActionsValue | null>(null);

// focus: the finding the address names (opened, scrolled to and highlighted); findingHref: the
// shareable address of a finding.
export type FindingLinks = { focus?: string | null; href?: (findingId: string) => string };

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

// The finding the address names, for its highlight.
export function useLinkedFinding(id: string): boolean {
  const context = useContext(FindingActionsContext);
  return Boolean(context?.linked) && context?.linked === id;
}

// The quick judgements of a card. "open" (reopen) is offered only when the finding is not open.
const CHOICES = ['false_positive', 'accepted_risk', 'fixed_by_user', 'open'] as const;

// The actions on one finding, where the reader reads it: this revision's judgement next to the
// project's current one, the quick judgement, the finding's link and the fix request. The
// judgement goes through the review API; the report's counts are never recomputed here.
export function FindingActions({ f }: { f: Finding }) {
  const context = useContext(FindingActionsContext);
  const [copied, setCopied] = useState<{ what: 'link' | 'request'; ok: boolean } | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const preview = useRef<HTMLPreElement>(null);
  useEffect(() => {
    if (copied?.ok !== true) return;
    const id = setTimeout(() => setCopied(null), 4000);
    return () => clearTimeout(id);
  }, [copied]);
  if (!context) return null;
  const { report, history, href } = context;
  const load = history?.load;
  const comparison = load?.state === 'ready' ? load.value : null;
  const status = comparison?.findings.find(s => s.findingID === f.id);
  const title = f.displayTitle ?? f.title;
  const link = href?.(f.id);
  // Built when asked for (copied or previewed), not for every card of a long report.
  const request = () => fixRequestText({ report, finding: f, link, current: status?.current ?? null });

  // Without a clipboard the text stays on screen to select: the opened preview, or the link itself.
  async function copy(what: 'link' | 'request', text: string) {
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
        {link && <button type="button" className="btn btn-sm btn-ghost-primary" aria-label={t.copyLinkLabel(title)} onClick={() => void copy('link', link)}>{t.copyLink}</button>}
        <button type="button" className="btn btn-sm btn-ghost-primary" aria-label={t.copyRequestLabel(title)} onClick={() => void copy('request', request())}>{t.copyRequest}</button>
      </div>
      <p role="status" className="small">{copied?.ok ? (copied.what === 'link' ? t.linkCopied : t.requestCopied) : ''}</p>
      {copied?.ok === false && <p role="alert" className="error">
        {copied.what === 'request' ? t.copyFailed : <>{t.linkCopyFailed} <code className="finding-link-text">{link}</code></>}
      </p>}
      <details className="finding-request-preview" open={previewOpen} onToggle={e => setPreviewOpen(e.currentTarget.open)}>
        <summary>{t.requestPreview}</summary>
        {previewOpen && <pre ref={preview} tabIndex={0} aria-label={t.requestPreview}>{request()}</pre>}
      </details>
    </div>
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
