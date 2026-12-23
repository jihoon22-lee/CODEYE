import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Skeleton } from './LoadState';
import { ApiError, type Api } from './api';
import type { Comparison, ComparisonEntry, FindingStatus } from './comparison';
import { describeError, formatInstant, shorten, type ErrorText } from './format';
import { newKey } from './idempotency';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko } from './locales/ko';
import { retryable } from './useRunPolling';

// Comparison header, per-finding comparison state and human review (docs/REPORT.md).
// Every state, count and disposition shown is the server's; labels are text, never colour only.

const t = ko.history;
export const HIDDEN = new Set(['accepted_risk', 'false_positive', 'suppressed']);

export type ComparisonLoad = { state: 'loading' } | { state: 'failed'; error: ErrorText } | { state: 'ready'; value: Comparison };

const pick = (labels: Record<string, string>, raw: string, unknown: (raw: string) => string) =>
  Object.hasOwn(labels, raw) ? labels[raw]! : unknown(shorten(raw, 40));
export const stateText = (state: string) => pick(t.states, state, t.stateUnknown);
export const dispositionText = (d: string) => pick(t.dispositions, d, t.dispositionUnknown);
const reasonText = (reason: string) => pick(t.reasons, reason, (raw) => raw);
const short = (id: string) => shorten(id, 8);

export function ErrorNote({ error }: { error: ErrorText }) {
  return (
    <p role="alert" className="error">
      {error.message}
      {error.detail ? <> {error.detail}</> : null}
      {error.requestId ? <small> {ko.errors.requestId(error.requestId)}</small> : null}
    </p>
  );
}

// A profile by the name it is chosen with; every other value is the server's own text.
const differenceValue = (key: string, value: string | null) => value === null ? t.none
  : key === 'profile' ? pick(analysisStagesKo.choice.names, value, raw => raw) : value;
function differenceKey(key: string): string {
  if (Object.hasOwn(t.differenceKeys, key)) return t.differenceKeys[key]!;
  const [kind, name, field] = key.split(':');
  if (kind === 'tool' && name && field) return t.toolKey(name, pick(t.toolFields, field, (raw) => raw));
  if (kind === 'review' && name) return t.reviewKey(name);
  return key;
}

// land: the address opened the report at its comparison (a trend link). Once the comparison has
// been read (or failed to be), so the page does not settle on a placeholder that then grows, the
// section scrolls into view and its heading takes the focus; only that once, never on a reload.
// lead: what stands between the heading and the comparison of the findings (a staged report's stage states).
export function ComparisonSection({ load, reload, land = false, lead }: { load: ComparisonLoad; reload: () => void; land?: boolean; lead?: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null);
  const landed = useRef(false);
  const settled = load.state !== 'loading';
  useEffect(() => {
    if (!land || !settled || landed.current || !heading.current) return;
    landed.current = true;
    heading.current.focus({ preventScroll: true });
    heading.current.closest('section')?.scrollIntoView?.({ block: 'start', behavior: 'instant' });
  }, [land, settled]);
  return (
    <section aria-labelledby="comparison-title" className="comparison" id="report-comparison">
      <h5 id="comparison-title" ref={heading} tabIndex={land ? -1 : undefined}>{t.title}</h5>
      {lead}
      {load.state === 'loading' && <Skeleton label={t.loading} shape="block" count={2} />}
      {load.state === 'failed' && (
        <>
          <ErrorNote error={{ ...load.error, message: `${t.loadFailed} ${load.error.message}` }} />
          <button type="button" onClick={reload}>
            {t.reload}
          </button>
        </>
      )}
      {load.state === 'ready' && <ComparisonHeader c={load.value} />}
    </section>
  );
}

function ComparisonHeader({ c }: { c: Comparison }) {
  const gone = c.entries.filter((e) => e.current.length === 0);
  return (
    <>
      {c.baseline && (
        <p>
          {t.baseline(short(c.baseline.runID), c.baseline.revision, formatInstant(c.baseline.createdAt))}
          <br />
          <small>{pick(t.selection, c.baseline.selection, (raw) => raw)}</small>
        </p>
      )}
      {!c.comparable && <p role="note">{c.notComparableReason ? pick(t.notComparable, c.notComparableReason, t.notComparableUnknown) : null}</p>}
      {c.baseline && c.compared === 'tool_results' && <p className="notice" role="note" data-compared="tool_results">{t.comparedTools}</p>}
      {c.baseline && (
        <>
          <h6>{t.differences}</h6>
          {c.differences.length === 0 ? (
            <p>{t.noDifferences}</p>
          ) : (
            <ul>
              {c.differences.map((d) => (
                <li key={d.key}>
                  {differenceKey(d.key)}: {t.change(differenceValue(d.key, d.baseline), differenceValue(d.key, d.current))}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {c.comparable && (
        <>
          <h6>{t.counts}</h6>
          <dl className="report-counts">
            {Object.keys(t.states).map((state) => (
              <div key={state}>
                <dt>{stateText(state)}</dt>
                <dd>{c.counts[state] ?? 0}</dd>
              </div>
            ))}
          </dl>
          {(c.unidentified.current > 0 || c.unidentified.baseline > 0) && <p>{t.unidentified(c.unidentified.current, c.unidentified.baseline)}</p>}
          <details>
            <summary>
              {t.gone} ({gone.length})
            </summary>
            {gone.length === 0 ? (
              <p>{t.goneNone}</p>
            ) : (
              <ul>
                {gone.map((e) => (
                  <li key={e.fingerprint + e.baseline[0]?.findingID}>
                    <strong>{stateText(e.state)}</strong> · {pick(t.producers, e.producer, (raw) => raw)} <code>{e.analyzer}</code> <code>{e.rule}</code>
                    {e.baseline.filter((o) => o.path !== '').map((o) => (
                      <div key={o.findingID}>
                        <code>
                          {o.path}:{o.startLine}
                        </code>
                      </div>
                    ))}
                    {e.reason && <div>{reasonText(e.reason)}</div>}
                    {e.moveCandidates.length > 0 && <div>{t.moveCandidates(e.moveCandidates.length)}</div>}
                  </li>
                ))}
              </ul>
            )}
          </details>
        </>
      )}
      <h6>{t.summary}</h6>
      <div className="table">
        <table>
          <thead>
            <tr>
              <th></th>
              {Object.values(t.summaryCounts).map((label) => (
                <th key={label}>{label}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {(
              [
                [t.summaryAt, c.summary.atPublication],
                [t.summaryNow, c.summary.current],
              ] as const
            ).map(([label, counts]) => (
              <tr key={label}>
                <th scope="row">{label}</th>
                {Object.keys(t.summaryCounts).map((key) => (
                  <td key={key}>{counts[key as 'total' | 'actionable' | 'hidden']}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

// The comparison state and current disposition shown next to a finding's title; both
// judgements when the current one differs from this revision's.
export function findingBadge(status: FindingStatus | undefined): string | null {
  if (!status) return null;
  const parts: string[] = [];
  if (status.state) parts.push(stateText(status.state));
  if (status.current !== status.publication) parts.push(t.judgementChanged(dispositionText(status.publication), dispositionText(status.current)));
  else if (status.current !== 'open') parts.push(dispositionText(status.current));
  return parts.length ? parts.join(' · ') : null;
}

type ReviewProps = { api: Api; comparison: Comparison; status: FindingStatus; entry: ComparisonEntry | undefined; onChanged: () => void };

export function FindingHistory({ api, comparison, status, entry, onChanged }: ReviewProps) {
  const r = status.review;
  return (
    <section className="finding-history">
      {entry && (
        <p>
          <strong>{stateText(entry.state)}</strong>
          {entry.state === 'new' && entry.reason && <> · {t.newBecause(reasonText(entry.reason))}</>}
          {entry.changes.length > 0 && <> · {t.changed(entry.changes.map((c) => pick(t.changeNames, c, (raw) => raw)).join(', '))}</>}
          {entry.ambiguous && <> · {t.ambiguous}</>}
          {entry.moveCandidates.length > 0 && <> · {t.moveCandidates(entry.moveCandidates.length)}</>}
        </p>
      )}
      <h6>{t.review}</h6>
      {/* Both judgements and the role notes lead the card (FindingActions); this is the record. */}
      <dl>
        <dt>{t.match}</dt>
        <dd>{pick(t.matches, status.match, t.matchUnknown)}</dd>
        {r && (
          <>
            <dt>{t.reviewReason}</dt>
            <dd>
              {dispositionText(r.disposition)}: {r.reason}
              <div>
                <small>
                  {t.reviewBy(r.version, short(r.actorID), formatInstant(r.createdAt))}
                  {r.expiresAt && <> · {t.expiresAt(formatInstant(r.expiresAt))}</>}
                  {r.pathPrefix && <> · {t.pathScope(r.pathPrefix)}</>}
                  {(r.runID !== comparison.runID || r.reportRevision !== comparison.revision) && <> · {t.reviewedOn(short(r.runID), r.reportRevision)}</>}
                </small>
              </div>
            </dd>
          </>
        )}
      </dl>
      {status.fingerprint && comparison.canReview && (
        <details className="finding-review-more">
          <summary>{t.moreReview}</summary>
          <ReviewForm api={api} comparison={comparison} status={status} onChanged={onChanged} />
        </details>
      )}
    </section>
  );
}

// End of the chosen local day, so "until 2026-12-01" still applies on that day.
function expiryInstant(day: string): Date | null {
  if (!day) return null;
  const d = new Date(day + 'T23:59:59');
  return Number.isNaN(d.getTime()) ? null : d;
}

// Recording one review of a finding: the same request rules for the card's quick judgement and
// the full form. One key per exact request (body and precondition) until the server answers it,
// so a retry after a lost response returns the recorded version instead of appending another.
export function useFindingReview(api: Api, comparison: Comparison, status: FindingStatus, onChanged: () => void) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [unknownOutcome, setUnknownOutcome] = useState(false);
  const key = useRef<{ request: string; key: string } | null>(null);
  async function record(review: { disposition: string; reason: string; expires_at: string | null; path_prefix: string | null }): Promise<boolean> {
    if (pending || !status.fingerprint) return false;
    const body = { fingerprint: status.fingerprint, ...review, run_id: comparison.runID, revision: comparison.revision, finding_id: status.findingID };
    const version = status.review?.version ?? null;
    const request = JSON.stringify([body, version]);
    if (key.current?.request !== request) key.current = { request, key: newKey() };
    setPending(true);
    setError(null);
    try {
      await api.createFindingReview(comparison.projectID, body, version, key.current.key);
      key.current = null;
      setUnknownOutcome(false);
      onChanged();
      return true;
    } catch (err) {
      const conflict = err instanceof ApiError && err.status === 409 && err.code === 'CONFLICT';
      setError(conflict ? { message: t.conflict, detail: null, requestId: err.requestId } : describeError(err));
      setUnknownOutcome(!conflict && retryable(err));
      // A version changed elsewhere: re-read so the next attempt uses the new precondition.
      if (conflict) onChanged();
      return false;
    } finally {
      setPending(false);
    }
  }
  return { record, pending, error, setError, unknownOutcome };
}

// The error of a recording attempt, with the note that a resend is safe when the outcome is unknown.
export function ReviewError({ error, unknownOutcome }: { error: ErrorText | null; unknownOutcome: boolean }) {
  return error && (
    <>
      <ErrorNote error={error} />
      {unknownOutcome && <p className="small">{t.retryNote}</p>}
    </>
  );
}

function ReviewForm({ api, comparison, status, onChanged }: Omit<ReviewProps, 'entry'>) {
  const [disposition, setDisposition] = useState(status.current === 'open' ? 'acknowledged' : 'open');
  const [reason, setReason] = useState('');
  const [expires, setExpires] = useState('');
  const [pathPrefix, setPathPrefix] = useState('');
  const [done, setDone] = useState(false);
  const { record, pending, error, setError, unknownOutcome } = useFindingReview(api, comparison, status, onChanged);
  const id = 'review-' + status.findingID;
  const scoped = disposition !== 'open';

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (pending || !status.fingerprint) return;
    setDone(false);
    if (reason.trim() === '') {
      setError({ message: t.reasonRequired, detail: null, requestId: null });
      return;
    }
    const expiry = scoped ? expiryInstant(expires) : null;
    if (expiry && expiry.getTime() <= Date.now()) {
      setError({ message: t.expiryPast, detail: null, requestId: null });
      return;
    }
    const saved = await record({
      disposition,
      reason: reason.trim(),
      expires_at: expiry ? expiry.toISOString() : null,
      path_prefix: scoped && pathPrefix.trim() ? pathPrefix.trim() : null,
    });
    if (saved) {
      setReason('');
      setDone(true);
    }
  }

  return (
    <form onSubmit={submit} aria-label={t.form} noValidate>
      <label>
        {t.disposition}
        <select value={disposition} onChange={(e) => setDisposition(e.target.value)}>
          {Object.entries(t.dispositions).map(([v, l]) => (
            <option key={v} value={v}>
              {l}
            </option>
          ))}
        </select>
      </label>
      <label>
        {t.reason}
        <textarea value={reason} onChange={(e) => setReason(e.target.value)} required maxLength={2000} aria-describedby={id + '-reason'} />
      </label>
      <p className="small" id={id + '-reason'}>
        {t.reasonHint}
      </p>
      {scoped ? (
        <>
          <label>
            {t.expires}
            <input type="date" value={expires} onChange={(e) => setExpires(e.target.value)} aria-describedby={id + '-expires'} />
          </label>
          <p className="small" id={id + '-expires'}>
            {t.expiresHint}
          </p>
          <label>
            {t.pathPrefix}
            <input value={pathPrefix} onChange={(e) => setPathPrefix(e.target.value)} maxLength={1024} spellCheck={false} aria-describedby={id + '-path'} />
          </label>
          <p className="small" id={id + '-path'}>
            {t.pathHint}
          </p>
        </>
      ) : (
        <p className="small">{t.openNote}</p>
      )}
      <button type="submit" className="primary" disabled={pending} aria-busy={pending}>
        {pending ? t.submitting : t.submit}
      </button>
      <ReviewError error={error} unknownOutcome={unknownOutcome} />
      {done && <p role="status">{t.saved}</p>}
    </form>
  );
}
