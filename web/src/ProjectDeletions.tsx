import { useCallback, useEffect, useRef, useState } from 'react';
import type { Api, ProjectDeletion } from './api';
import { describeError, formatInstant, label, type ErrorText } from './format';
import { ko } from './locales/ko';
import { LoadError } from './LoadState';
import { ErrorNote } from './RunPanel';

const t = ko.projectDeletion;
// While a deletion runs, its progress is read again this often.
const POLL_MS = 2000;
// The state's colour repeats its word (the run status tones).
const STATE_TONES: Record<string, string> = { running: 'tone-info', failed: 'tone-bad', completed: 'tone-ok' };

// The project deletions the server carries out in the background (docs/GUIDE.md): the running and
// failed ones the user owns or asked for (an administrator sees all), and the one just requested
// even after it completed. Every state, count and reason comes from the server's job row.
export function ProjectDeletions({ api, requested }: { api: Api; requested: ProjectDeletion | null }) {
  const [items, setItems] = useState<ProjectDeletion[]>([]);
  const [error, setError] = useState<ErrorText | null>(null);
  const [reads, setReads] = useState(0);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const reread = useCallback(() => setReads(n => n + 1), []);

  useEffect(() => {
    const abort = new AbortController();
    api.listProjectDeletions(abort.signal).then(list => {
      setItems(list);
      setError(null);
    }, e => {
      if (!abort.signal.aborted) setError(describeError(e));
    });
    return () => abort.abort();
  }, [api, reads, requested]);

  // The list merges the one just requested (the 202 answer) until the server's list has it.
  const shown = merge(items, requested).filter(d => d.state !== 'completed' || d.project_id === requested?.project_id);
  const running = shown.some(d => d.state === 'running');
  // Every answer, a failed read included, schedules the next read while a deletion runs.
  useEffect(() => {
    if (!running) return;
    timer.current = setTimeout(reread, POLL_MS);
    return () => { if (timer.current) clearTimeout(timer.current); };
  }, [running, items, error, reread]);

  if (shown.length === 0 && error === null) return null;
  return <section className="section" aria-labelledby="deletions-title">
    <h2 id="deletions-title">{t.title}</h2>
    {requested && <p role="status">{t.requested(requested.project_name)}</p>}
    {error && <LoadError error={error} prefix={t.loadFailed} onRetry={reread} retryLabel={t.reload} />}
    <ul className="plain">
      {shown.map(d => <DeletionItem key={d.project_id} api={api} deletion={d} onRetried={reread} />)}
    </ul>
  </section>;
}

function merge(items: ProjectDeletion[], requested: ProjectDeletion | null): ProjectDeletion[] {
  if (requested === null || items.some(d => d.project_id === requested.project_id)) return items;
  return [requested, ...items];
}

function DeletionItem({ api, deletion: d, onRetried }: { api: Api; deletion: ProjectDeletion; onRetried: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  async function retry() {
    setBusy(true);
    setError(null);
    try {
      await api.retryProjectDeletion(d.project_id);
      onRetried();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }
  const id = `deletion-${d.project_id}`;
  return <li aria-labelledby={id}>
    <p><strong id={id}>{d.project_name}</strong> <span className={'badge' + (Object.hasOwn(STATE_TONES, d.state) ? ' ' + STATE_TONES[d.state] : '')}>{label(t.states, d.state)}</span></p>
    <p className="small">{label(t.phases, d.phase)} · {t.runs(d.runs_total)}</p>
    {d.phase === 'deleting_rows' && <p className="small">{t.rows(d.step, d.steps, d.rows_deleted)}</p>}
    {(d.phase === 'removing_files' || d.phase === 'finishing' || d.phase === 'done' || d.files_removed + d.files_kept + d.files_failed > 0) &&
      <p className="small">{t.files(d.files_removed, d.files_kept, d.files_failed, d.files_total)}</p>}
    {d.waiting_reason && <p className="small">{label(t.waiting, d.waiting_reason)}</p>}
    {d.blocking_runs.length > 0 && <p className="small">{t.blockingRuns}: <code>{d.blocking_runs.join(', ')}</code></p>}
    {d.failure_reason && <p role="alert" className="error">{label(t.failures, d.failure_reason)}</p>}
    {d.conflict_table && <p className="small">{t.conflict(d.conflict_table)}</p>}
    {d.finished_at && <p className="small">{t.finished(formatInstant(d.finished_at))}</p>}
    {d.state === 'failed' && <div className="actions">
      <button type="button" onClick={retry} disabled={busy} aria-busy={busy}>{busy ? t.retrying : t.retry}</button>
    </div>}
    {error && <ErrorNote error={error} />}
  </li>;
}
