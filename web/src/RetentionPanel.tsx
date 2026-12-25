import { useEffect, useState } from 'react';
import { ApiError, type Api, type RetentionStatus, type RetentionSweep } from './api';
import { describeError, formatInstant, label, type ErrorText } from './format';
import { ko } from './locales/ko';
import { ErrorNote } from './LoadState';

const t = ko.retention;

// formatBytes is a byte count in binary units (1 KiB = 1024 bytes).
export function formatBytes(n: number): string {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return i === 0 ? `${n} B` : `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
}

// The periodic retention of the administrator's service tab (docs/OPERATIONS.md): this service's
// settings, the latest controller sweep and the latest sweep of every node, what waits to be removed,
// and the project deletions in progress. Every number comes from the server's sweep rows.
export function RetentionPanel({ api, onForbidden }: { api: Api; onForbidden: () => void }) {
  const [status, setStatus] = useState<RetentionStatus | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loading, setLoading] = useState(true);
  const [reads, setReads] = useState(0);
  useEffect(() => {
    const abort = new AbortController();
    setLoading(true);
    api.getRetention(abort.signal).then(s => {
      setStatus(s);
      setError(null);
    }, e => {
      if (abort.signal.aborted) return;
      if (e instanceof ApiError && e.status === 403) onForbidden();
      setError(describeError(e));
    }).finally(() => { if (!abort.signal.aborted) setLoading(false); });
    return () => abort.abort();
  }, [api, reads, onForbidden]);

  return <section className="panel" aria-labelledby="retention-title" aria-busy={loading}>
    <h3 id="retention-title">{t.title}</h3>
    {/* What the sweep keeps and removes: folded under one line; the settings and counts below stay in view. */}
    <details className="disclosure" data-retention-intro><summary>{t.introTitle}</summary><p className="small">{t.intro}</p></details>
    {loading && status === null && <p className="small">{t.loading}</p>}
    {error && <><ErrorNote error={{ ...error, message: `${t.loadFailed} ${error.message}` }} />
      <div className="actions"><button type="button" onClick={() => setReads(n => n + 1)}>{t.reload}</button></div></>}
    {status && <>
      {status.mode && status.every_seconds != null && status.older_than_seconds != null &&
        <p>{t.settings(label(t.modes, status.mode), Math.round(status.every_seconds / 3600), Math.round(status.older_than_seconds / 86400))}</p>}
      {status.mode === 'report' && <p className="small">{t.reportHint}</p>}
      <h4>{t.controller}</h4>
      {status.controller ? <Sweep sweep={status.controller} /> : <p className="small">{t.never}</p>}
      {status.nodes.length === 0 ? <p className="small">{t.noNodes}</p>
        : status.nodes.map(n => <div key={n.node_id ?? ''}><h4>{t.node(n.node_name ?? n.node_id ?? '')}</h4><Sweep sweep={n} /></div>)}
      <p className="small">{t.files(status.files_queued, status.files_failed)}</p>
      <p className="small">{t.deletions(status.deletions_running, status.deletions_failed)}</p>
    </>}
  </section>;
}

function Sweep({ sweep: s }: { sweep: RetentionSweep }) {
  if (s.finished_at === null) return <p className="small">{t.running(formatInstant(s.started_at))}</p>;
  return <>
    <p className="small">{t.last(formatInstant(s.finished_at), label(t.outcomes, s.outcome ?? ''))} · {label(t.modes, s.mode)}</p>
    <p className="small">{t.counts(s.mode, s.candidates, formatBytes(s.candidate_bytes), s.removed, formatBytes(s.removed_bytes), s.failed)}</p>
    {s.reason && <p className={s.outcome === 'failed' ? 'error' : 'small'}>{label(t.reasons, s.reason)}</p>}
    {s.more && <p className="small">{t.more}</p>}
    {keptOld(s) > 0 && <p className="small">{t.keptOld(keptOld(s))}</p>}
  </>;
}

// keptOld counts the old node directories a sweep kept because it could not show their attempt
// finished with a confirmed cleanup (detail keys <kind>_kept_<reason>).
function keptOld(s: RetentionSweep): number {
  return Object.entries(s.detail ?? {}).reduce((n, [k, v]) => (/^(workspace|snapshot|retired_agent)_kept_/.test(k) ? n + v : n), 0);
}
