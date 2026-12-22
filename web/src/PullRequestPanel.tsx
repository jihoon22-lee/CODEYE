import { useState } from 'react';
import type { Api } from './api';
import { describeError, type ErrorText } from './format';
import { ko } from './locales/ko';
import { shortSHA, type CommentPreview, type InlineComments, type RunPullRequest } from './pullRequest';
import { ErrorNote } from './RunPanel';

const t = ko.pullRequest;

// The line comments of the run, as recorded: the state, how many findings went on the changed
// lines (this run and earlier ones), how many stayed in the result comment, and why.
function InlineLine({ inline }: { inline: InlineComments }) {
  const state = Object.hasOwn(t.inlineStates, inline.state) ? t.inlineStates[inline.state] : inline.state;
  const reason = inline.reason && (Object.hasOwn(t.inlineReasons, inline.reason) ? t.inlineReasons[inline.reason] : inline.reason);
  const summaryOnly = inline.outside_changes + inline.over_limit + inline.not_posted;
  const counted = inline.state !== 'off' && inline.state !== 'pending';
  return <p className="small" data-inline-state={inline.state}>
    {t.inline}: {state}
    {counted && <> · {t.inlineCounts(inline.posted, inline.already_posted, summaryOnly)}</>}
    {reason && <> ({reason})</>}
    {inline.review_url && <> · <a href={inline.review_url} target="_blank" rel="noreferrer noopener">{t.openReview}</a></>}
  </p>;
}

// The pull-request line of a run: which pull request and commits the run analyzes, the state
// of its result comment, and the preview of that comment (nothing is posted). staged: the
// thirteen stages look only at what the change touches.
export function PullRequestPanel({ api, runId, pr, hasReport, staged = false }: { api: Api; runId: string; pr: RunPullRequest; hasReport: boolean; staged?: boolean }) {
  const [preview, setPreview] = useState<CommentPreview | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loading, setLoading] = useState(false);
  const repo = pr.repository.replace(/^github\.com\//, '');
  const fork = pr.head_repository !== '' && pr.head_repository.toLowerCase() !== repo.toLowerCase();
  const c = pr.comment;
  // A pending row with an address: the result comment is up and only the
  // line comments are tried again.
  const state = c.state === 'pending' && c.url ? t.commentPostedLinesPending
    : Object.hasOwn(t.commentStates, c.state) ? t.commentStates[c.state] : c.state;
  // The result comment's reasons are the same GitHub codes as the line comments'.

  async function show() {
    setLoading(true);
    setError(null);
    try {
      setPreview(await api.previewPullRequestComment(runId));
    } catch (e) {
      setError(describeError(e));
    } finally {
      setLoading(false);
    }
  }

  return <section className="pull-request" aria-label={t.label}>
    <p>
      <a href={pr.url} target="_blank" rel="noreferrer noopener">{t.line(pr.number, repo)}</a>{' '}
      {t.commits(pr.head_ref, shortSHA(pr.head_sha), pr.base_ref, shortSHA(pr.base_sha))}
      {fork && <> {t.fork(pr.head_repository)}</>} {staged ? t.filesStaged(pr.changed_files) : t.files(pr.changed_files)}
    </p>
    <p className="small">
      {t.comment}: {state}
      {c.reason && <> ({Object.hasOwn(t.inlineReasons, c.reason) ? t.inlineReasons[c.reason] : c.reason})</>}
      {c.url && <> · <a href={c.url} target="_blank" rel="noreferrer noopener">{t.openComment}</a></>}
    </p>
    {c.inline && <InlineLine inline={c.inline} />}
    {hasReport && <div className="actions">
      <button type="button" onClick={show} disabled={loading} aria-busy={loading}>{t.preview}</button>
    </div>}
    {error && <ErrorNote error={error} />}
    {preview && <div>
      <p className="small">{t.previewNote}{preview.head_moved && preview.current_head_sha && <> {t.headMoved(shortSHA(preview.current_head_sha))}</>}</p>
      <pre className="comment-preview" style={{ whiteSpace: 'pre-wrap' }} aria-label={t.preview}>{preview.body}</pre>
    </div>}
  </section>;
}
