import { useId, useState, type FormEvent } from 'react';
import { ApiError, type Api } from './api';
import { describeError, formatInstant, shorten, type ErrorText } from './format';
import type { GitHubCapability, GitHubPermissionCheck } from './githubCredentials';
import { githubPermissionsKo as p } from './locales/github-credentials-ko';
import { ErrorNote } from './RunPanel';

// The administrator's permission check (docs/GITHUB.md#권한-확인): what the platform credential of a
// host may do on a repository, capability by capability, from the service's structured states and
// reasons. Only granted is shown as possible; unknown and not checked say so. A missing capability
// says what the user loses and where it is granted. The check never blocks anything.

const repositoryForm = /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}\/[A-Za-z0-9._-]{1,100}$/;

const label = (table: Record<string, string>, raw: string, unknown: (raw: string) => string) =>
  Object.hasOwn(table, raw) ? table[raw]! : unknown(shorten(raw, 64));

export function GitHubPermissions({ api, hosts, onForbidden }: { api: Api; hosts: string[]; onForbidden: () => void }) {
  const id = useId();
  const [host, setHost] = useState(hosts[0] ?? '');
  const [repository, setRepository] = useState('');
  const [invalid, setInvalid] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [result, setResult] = useState<GitHubPermissionCheck | null>(null);
  if (hosts.length === 0) return null;
  const chosen = hosts.includes(host) ? host : hosts[0]!;

  async function submit(e: FormEvent) {
    e.preventDefault();
    const repo = repository.trim();
    if (repo !== '' && !repositoryForm.test(repo)) { setInvalid(true); return; }
    setBusy(true);
    setError(null);
    try {
      setResult(await api.checkGitHubPermissions(chosen, repo));
    } catch (err) {
      setResult(null);
      setError(describeError(err));
      if (err instanceof ApiError && err.status === 403) onForbidden();
    } finally {
      setBusy(false);
    }
  }

  return <section className="panel" aria-labelledby={id + '-title'}>
    <h3 id={id + '-title'}>{p.title}</h3>
    <p className="small">{p.intro}</p>
    <form onSubmit={submit} noValidate>
      <div className="field">
        <label htmlFor={id + '-host'}>{p.host}</label>
        <select id={id + '-host'} value={chosen} onChange={e => setHost(e.target.value)}>
          {hosts.map(h => <option key={h} value={h}>{h}</option>)}
        </select>
      </div>
      <div className="field">
        <label htmlFor={id + '-repo'}>{p.repository}</label>
        <input id={id + '-repo'} type="text" autoComplete="off" spellCheck={false} value={repository} aria-invalid={invalid}
          aria-describedby={invalid ? id + '-repo-error' : undefined} onChange={e => { setRepository(e.target.value); setInvalid(false); }} />
        {invalid && <small id={id + '-repo-error'} role="alert" className="error">{p.repositoryInvalid}</small>}
      </div>
      <button type="submit" className="primary" disabled={busy} aria-busy={busy}>{busy ? p.checking : p.submit}</button>
    </form>
    {error && <ErrorNote error={{ ...error, message: `${p.failed} ${error.message}` }} />}
    {result && <PermissionResult result={result} />}
  </section>;
}

function PermissionResult({ result }: { result: GitHubPermissionCheck }) {
  const target = result.repository ? `${result.host}/${result.repository}` : `${result.host} ${p.tokenOnly}`;
  const inst = result.installation;
  const [c0, c1, c2] = p.columns;
  return <div aria-live="polite">
    <p className="small">
      {p.tokenKind(label(p.tokenKinds, result.token_kind, x => x))}
      {result.account && <> · {p.account(result.account)}</>}
      {result.scopes && result.scopes.length > 0 && <> · {p.scopes(result.scopes.join(', '))}</>}
    </p>
    {inst && <p className="small">
      {inst.repository_selection === 'all' ? p.installation.all : inst.repository_selection === 'selected' ? p.installation.selected(inst.total_count) : p.installation.unknown}
      {inst.includes_repository !== null && <> · {inst.includes_repository ? p.installation.includes : p.installation.excludes}</>}
    </p>}
    <div className="table stack"><table role="table">
      <caption>{p.caption(target)}</caption>
      <thead role="rowgroup"><tr role="row">{p.columns.map(c => <th key={c} scope="col" role="columnheader">{c}</th>)}</tr></thead>
      <tbody role="rowgroup">{result.capabilities.map(c => <CapabilityRow key={c.name} c={c} labels={[c0, c1, c2]} />)}</tbody>
    </table></div>
    <p className="small">{p.checkedAt(formatInstant(result.checked_at))}</p>
  </div>;
}

// The state's colour repeats its word and mark (the run status tones); an unknown state has none.
const STATE_TONES: Record<string, string> = { granted: 'tone-ok', missing: 'tone-bad', unknown: 'tone-warn', not_checked: 'tone-neutral' };

function CapabilityRow({ c, labels }: { c: GitHubCapability; labels: readonly string[] }) {
  const known = Object.hasOwn(p.capabilities, c.name) ? p.capabilities[c.name]! : null;
  // What is lost is said when GitHub refuses (missing) or cannot tell (unknown); a check that stopped
  // before the capability says only why.
  const explain = known !== null && (c.state === 'missing' || c.state === 'unknown');
  return <tr role="row" data-capability={c.name} data-state={c.state}>
    <td role="cell" data-label={labels[0]}>{known ? known.name : shorten(c.name, 64)}<br /><code className="small">{c.name}</code></td>
    <td role="cell" data-label={labels[1]}>
      <span className={'badge' + (Object.hasOwn(STATE_TONES, c.state) ? ' ' + STATE_TONES[c.state] : '')}>{label(p.states, c.state, p.stateUnknown)}</span>
      <p className="small">{label(p.reasons, c.reason, p.reasonUnknown)}</p>
    </td>
    <td role="cell" data-label={labels[2]}>
      {explain && known && <>
        <span>{c.state === 'unknown' ? p.ifMissing(known.lose) : known.lose}</span>
        {c.state === 'unknown' && <p className="small">{p.notGranted}</p>}
        <p className="small">{p.grantHere(known.grant)}</p>
      </>}
    </td>
  </tr>;
}
