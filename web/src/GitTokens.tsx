import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { LoadError, Skeleton } from './LoadState';
import { ApiError, type Api } from './api';
import { describeError, shorten, type ErrorText } from './format';
import type { GitCredential } from './gitCredentials';
import { gitTokensKo as g } from './locales/git-tokens-ko';
import { ko as t } from './locales/ko';
import { ErrorNote } from './RunPanel';
import { HelpLink } from './HelpLink';

// The caller's own personal Git access tokens on the account screen: one row per configured host with
// its state and account, a password input to save (checked by the service before it is kept), a
// re-check and a removal. The pasted value lives only in the input element and is never read back.

const label = (table: Record<string, string>, raw: string, unknown: (raw: string) => string) =>
  Object.hasOwn(table, raw) ? table[raw]! : unknown(shorten(raw, 64));

function errorText(e: unknown): ErrorText {
  const text = describeError(e);
  return e instanceof ApiError && Object.hasOwn(g.errors, e.code) ? { ...text, message: g.errors[e.code]! } : text;
}

export function GitTokens({ api }: { api: Api }) {
  const [items, setItems] = useState<GitCredential[] | null>(null);
  const [fetchAvailable, setFetchAvailable] = useState(true);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loads, setLoads] = useState(0);
  const reload = useCallback(() => setLoads(n => n + 1), []);
  useEffect(() => {
    const abort = new AbortController();
    api.listGitCredentials(abort.signal).then(
      v => { setItems(v.items); setFetchAvailable(v.personal_fetch_available); setError(null); },
      e => { if (!abort.signal.aborted) setError(describeError(e)); },
    );
    return () => abort.abort();
  }, [api, loads]);
  const replace = (item: GitCredential) => {
    setItems(list => list && list.map(x => (x.host === item.host ? item : x)));
    setFetchAvailable(item.personal_fetch_available);
  };
  // Only a stored token makes runs wait for the service's agent, so the line shows only then.
  const waits = !fetchAvailable && items?.some(x => x.state !== 'none');
  return <section className="panel" aria-labelledby="git-tokens-title">
    {/* How to make a token and what happens when it is refused is in the guide; that the token is
        stored on the service and not shown again stays in view. */}
    <div className="page-head"><h3 id="git-tokens-title">{g.title}</h3><HelpLink href={t.help.account} /></div>
    <p className="small">{g.hint}</p>
    {error && <LoadError error={error} prefix={g.loadFailed} onRetry={reload} retryLabel={t.accounts.admin.reload} />}
    {items === null && !error && <Skeleton label={t.accounts.admin.loading} shape="table" />}
    {waits && <p role="status" className="small">{g.fetchUnavailable}</p>}
    {items?.length === 0 && <p>{g.empty}</p>}
    {items && items.length > 0 && <ul className="stack">{items.map(item => <TokenRow key={item.host} api={api} item={item} onChange={replace} />)}</ul>}
  </section>;
}

function TokenRow({ api, item, onChange }: { api: Api; item: GitCredential; onChange: (i: GitCredential) => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [wait, setWait] = useState<number | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const tokenInput = useRef<HTMLInputElement>(null);
  async function mutate(run: () => Promise<GitCredential>, done: string) {
    setBusy(true);
    setError(null);
    setWait(null);
    setNotice(null);
    try {
      onChange(await run());
      setNotice(done);
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) setWait(e.retryAfter ?? 60);
      else setError(errorText(e));
    } finally {
      if (tokenInput.current) tokenInput.current.value = '';
      setBusy(false);
    }
  }
  function save(e: FormEvent) {
    e.preventDefault();
    const token = tokenInput.current?.value.trim() ?? '';
    if (token === '') return;
    void mutate(() => api.saveGitCredential(item.host, token), g.saved(item.host));
  }
  const stored = item.state !== 'none';
  // The host and its stored state beside the token field on a desktop window.
  return <li className="form-with-side">
    <p><code>{item.host}</code>{' '}<span className="badge">{label(g.states, item.state, g.stateUnknown)}</span>
      {item.login && <span className="small">{' '}{g.login(item.login)}</span>}
      {item.token_kind && <span className="small">{' · '}{label(g.kinds, item.token_kind, x => x)}</span>}</p>
    {item.can_save && <form onSubmit={save}>
      <input ref={tokenInput} type="password" autoComplete="off" spellCheck={false} aria-label={g.tokenInput(item.host)} disabled={busy} />
      <button type="submit" disabled={busy} aria-busy={busy}>{busy ? g.saving : g.save}</button>
    </form>}
    {stored && <p>
      <button type="button" onClick={() => void mutate(() => api.checkGitCredential(item.host), g.checked(item.host))} disabled={busy} aria-label={g.checkFor(item.host)}>{g.check}</button>{' '}
      <button type="button" onClick={() => void mutate(() => api.removeGitCredential(item.host), g.removed(item.host))} disabled={busy} aria-label={g.removeFor(item.host)}>{g.remove}</button>
    </p>}
    <div aria-live="polite">
      {notice && <p role="status" className="small">{notice}</p>}
      {wait !== null && <p role="alert" className="small">{g.wait(wait)}</p>}
    </div>
    {error && <ErrorNote error={error} />}
  </li>;
}
