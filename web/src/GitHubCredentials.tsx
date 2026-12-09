import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { LoadError, Skeleton } from './LoadState';
import { ApiError, type Api } from './api';
import { describeError, formatInstant, shorten, type ErrorText } from './format';
import type { GitHubCheck, GitHubCredential, GitHubCredentials as Credentials } from './githubCredentials';
import { GitHubPermissions } from './GitHubPermissions';
import { githubCredentialsKo as g } from './locales/github-credentials-ko';
import { ko as t } from './locales/ko';
import { ErrorNote } from './RunPanel';

// The platform GitHub credentials on the administrator's Git provider tab: each host's state and reason
// (the same structured values codeye status shows), the last check, and a re-check of the stored token.
// Every text comes from a code; an unknown code is shown as it is, shortened, never guessed.

const label = (table: Record<string, string>, raw: string, unknown: (raw: string) => string) =>
  Object.hasOwn(table, raw) ? table[raw]! : unknown(shorten(raw, 64));

function checkText(c: GitHubCheck, account: string | null): string {
  const result = label(g.results, c.result, g.resultUnknown);
  return c.result === 'valid' && account ? `${result} (${g.account(account)})` : result;
}

export function GitHubCredentials({ api, onForbidden }: { api: Api; onForbidden: () => void }) {
  const [data, setData] = useState<Credentials | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loads, setLoads] = useState(0);
  const reload = useCallback(() => setLoads(n => n + 1), []);
  useEffect(() => {
    const abort = new AbortController();
    api.listGitHubCredentials(abort.signal).then(
      v => { setData(v); setError(null); },
      e => {
        if (abort.signal.aborted) return;
        setError(describeError(e));
        if (e instanceof ApiError && e.status === 403) onForbidden();
      },
    );
    return () => abort.abort();
  }, [api, loads, onForbidden]);
  const replace = (item: GitHubCredential) => setData(d => d && { ...d, items: d.items.map(x => (x.host === item.host ? item : x)) });

  return <section className="panel" aria-labelledby="github-credentials-title">
    <h3 id="github-credentials-title">{g.title}</h3>
    {/* The rest of the introduction is in the guide; that the value is never shown stays in view. */}
    <p className="small">{g.valueHidden}</p>
    {error && <LoadError error={error} prefix={g.loadFailed} onRetry={reload} retryLabel={t.accounts.admin.reload} />}
    {data === null && !error && <Skeleton label={t.accounts.admin.loading} shape="table" />}
    {data && !data.managed && <p>{g.unmanaged}</p>}
    {data?.managed && data.items.length === 0 && <p>{g.empty}</p>}
    {data?.managed && data.items.length > 0 && <div className="table stack"><table role="table">
      <caption>{g.caption}</caption>
      <thead role="rowgroup"><tr role="row">{g.columns.map(c => <th key={c} scope="col" role="columnheader">{c}</th>)}</tr></thead>
      <tbody role="rowgroup">{data.items.map(item => <CredentialRow key={item.host} api={api} item={item} onChecked={replace} onForbidden={onForbidden} />)}</tbody>
    </table></div>}
    <p className="small">{g.limits}</p>
    {data?.managed && <GitHubPermissions api={api} hosts={data.items.filter(i => i.kind !== null).map(i => i.host)} onForbidden={onForbidden} />}
  </section>;
}

// What an error of saving a token says: the codes of this request first, then the shared texts.
function saveErrorText(e: unknown): ErrorText {
  const text = describeError(e);
  return e instanceof ApiError && Object.hasOwn(g.saveErrors, e.code) ? { ...text, message: g.saveErrors[e.code]! } : text;
}

function CredentialRow({ api, item, onChecked, onForbidden }: { api: Api; item: GitHubCredential; onChecked: (i: GitHubCredential) => void; onForbidden: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [wait, setWait] = useState<number | null>(null);
  const [done, setDone] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  // The pasted token lives only in the input element: it is read once on submit and cleared when the request ends.
  const tokenInput = useRef<HTMLInputElement>(null);
  const [c0, c1, c2, c3] = g.columns;
  async function mutate(run: () => Promise<GitHubCredential>, text: (saved: GitHubCredential) => string) {
    setBusy(true);
    setError(null);
    setWait(null);
    setDone(false);
    setNotice(null);
    try {
      const saved = await run();
      onChecked(saved);
      setNotice(text(saved));
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) setWait(e.retryAfter ?? 60);
      else setError(saveErrorText(e));
      if (e instanceof ApiError && e.status === 403) onForbidden();
    } finally {
      if (tokenInput.current) tokenInput.current.value = '';
      setBusy(false);
    }
  }
  function save(e: FormEvent) {
    e.preventDefault();
    const token = tokenInput.current?.value.trim() ?? '';
    if (token === '') return;
    void mutate(() => api.saveGitHubToken(item.host, token), saved => g.saved(item.host, saved.account));
  }
  async function check() {
    setBusy(true);
    setError(null);
    setWait(null);
    setDone(false);
    setNotice(null);
    try {
      onChecked(await api.checkGitHubCredential(item.host));
      setDone(true);
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) setWait(e.retryAfter ?? 60);
      else setError(describeError(e));
      if (e instanceof ApiError && e.status === 403) onForbidden();
    } finally {
      setBusy(false);
    }
  }
  const reason = item.reason === null ? null : label(g.reasons, item.reason, g.reasonUnknown);
  // A token file problem is shown on its own when it is not already the reason (a kept credential).
  const fileProblem = item.token_file !== null && item.token_file !== 'ok' && item.token_file !== item.reason ? label(g.reasons, item.token_file, g.reasonUnknown) : null;
  const by = item.last_check === null ? null : item.last_check.checked_by === 'start' ? g.checkedBy.start : g.checkedBy.administrator(item.last_check.checked_by_username);
  return <tr role="row">
    <td role="cell" data-label={c0}><code>{item.host}</code><br /><span className="small">{item.kind === null ? g.notApproved : label(g.kinds, item.kind, x => x)}</span></td>
    <td role="cell" data-label={c1}>
      <span className="badge">{label(g.states, item.state, g.stateUnknown)}</span>
      {reason && <p className="small">{reason}</p>}
      {fileProblem && <p className="small">{g.tokenFile(fileProblem)}</p>}
      <p className="small">{g.source(item.source)}</p>
      {item.personal_tokens ? <p className="small">{g.personalTokens(item.personal_tokens)}</p> : null}
    </td>
    <td role="cell" data-label={c2}>
      {item.last_check === null ? <span className="small">{g.never}</span> : <>
        <span>{checkText(item.last_check, item.account)}</span><br />
        <span className="small">{g.checkedAt(formatInstant(item.last_check.checked_at), by!)}</span>
      </>}
    </td>
    <td role="cell" data-label={c3}>
      {item.can_check
        ? <button type="button" onClick={() => void check()} disabled={busy} aria-busy={busy} aria-label={g.checkFor(item.host)}>{busy ? g.checking : g.check}</button>
        : <span className="small">{g.noToken}</span>}
      {item.can_save && <form onSubmit={save}>
        <input ref={tokenInput} type="password" autoComplete="off" spellCheck={false} aria-label={g.tokenInput(item.host)} disabled={busy} />
        <button type="submit" disabled={busy} aria-busy={busy}>{busy ? g.saving : g.save}</button>
        {(item.config_source !== null || /^(env|file) /.test(item.source)) && <p className="small">{g.configWins(item.config_source ?? item.source)}</p>}
      </form>}
      {item.can_remove && <button type="button" onClick={() => void mutate(() => api.removeGitHubToken(item.host), () => g.removed(item.host))} disabled={busy} aria-label={g.removeFor(item.host)}>{g.remove}</button>}
      <div aria-live="polite">
        {notice && <p role="status" className="small">{notice}</p>}
        {done && <p role="status" className="small">{g.checked(item.host)}</p>}
        {wait !== null && <p role="alert" className="small">{g.checkWait(wait)}</p>}
      </div>
      {error && <ErrorNote error={error} />}
    </td>
  </tr>;
}
