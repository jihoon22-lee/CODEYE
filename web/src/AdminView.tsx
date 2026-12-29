import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { AgentQueuePanel } from './AgentQueuePanel';
import { ErrorNote, LoadError, Skeleton } from './LoadState';
import { userLabel, type AdminProvider, type UserView } from './accounts';
import { AdminUsers } from './AdminUsers';
import { ServiceHealth } from './ServiceHealth';
import { ApiError, type Api, type ServiceAddress, type ServiceAddressKind, type ServiceSettings, type ServiceSettingsPatch } from './api';
import { CopyText } from './CopyText';
import { AuditLog, type ActorOption } from './AuditLog';
import { describeError, shorten, type ErrorText } from './format';
import { GitHubCredentials } from './GitHubCredentials';
import { HelpLink } from './HelpLink';
import { ko as t } from './locales/ko';
import { RuntimePathForm } from './RuntimePathForm';
import { OpenCodeSettings } from './OpenCodeSettings';
import { RetentionPanel } from './RetentionPanel';
import { useTabStrip } from './scrollStrip';
import type { SessionController } from './session';

// The administrator area: accounts, the service (the address to share and its switches), the approved Git hosts and the server-wide
// audit log. Being an administrator opens no project; one line under the title says so.

export type AdminTab = 'users' | 'service' | 'runtimes' | 'opencode' | 'providers' | 'audit';
const TABS: AdminTab[] = ['users', 'service', 'runtimes', 'opencode', 'providers', 'audit'];
// The guide section each tab's one help link opens.
const HELP: Record<AdminTab, string> = { users: t.help.adminUsers, service: t.help.adminService, runtimes: t.help.adminRuntimes,
  opencode: t.help.adminOpenCode, providers: t.help.adminProviders, audit: t.help.adminAudit };
// Pickers need every user; the list is small in practice, so follow the cursor to a fixed bound.
const MAX_USER_PAGES = 50;

export type UsersState = { items: UserView[]; truncated: boolean; error: ErrorText | null; loading: boolean };

// initialTab follows the address (#/admin/<tab>); onTab lets the app record a chosen tab there.
type Props = { api: Api; controller: SessionController; me: string; initialTab: AdminTab; onTab?: (tab: AdminTab) => void };

export function AdminView({ api, controller, me, initialTab, onTab }: Props) {
  const [tab, setTab] = useState(initialTab);
  useEffect(() => setTab(initialTab), [initialTab]);
  const [users, setUsers] = useState<UsersState>({ items: [], truncated: false, error: null, loading: true });
  const [loads, setLoads] = useState(0);
  const reloadUsers = useCallback(() => setLoads(n => n + 1), []);
  // A read of the user list is in flight: opening the tab again does not start another.
  const usersReading = useRef(false);
  const s = t.accounts.admin;
  // A 403 here means the admin role is gone: re-read the session so the area disappears.
  const forbidden = useCallback(() => { void controller.refresh(); }, [controller]);

  useEffect(() => {
    const abort = new AbortController();
    usersReading.current = true;
    (async () => {
      setUsers(u => ({ ...u, loading: true, error: null }));
      const items: UserView[] = [];
      let cursor: string | null = null;
      for (let page = 0; page < MAX_USER_PAGES; page++) {
        const result = await api.listUsers(cursor, abort.signal);
        items.push(...result.items);
        cursor = result.next_cursor;
        if (!cursor) break;
      }
      setUsers({ items, truncated: cursor !== null, error: null, loading: false });
    })().catch(e => {
      if (abort.signal.aborted) return;
      setUsers(u => ({ ...u, error: describeError(e), loading: false }));
      if (e instanceof ApiError && e.status === 403) forbidden();
    }).finally(() => { if (!abort.signal.aborted) usersReading.current = false; });
    return () => { abort.abort(); usersReading.current = false; };
  }, [api, loads, forbidden]);

  const actors: ActorOption[] = users.items.map(u => ({ id: u.id, label: userLabel(u) }));
  const loadAudit = useCallback((filter: Parameters<Api['listAudit']>[0], cursor: string | null, signal?: AbortSignal) => api.listAudit(filter, cursor, signal), [api]);
  // The settings carry the service addresses and the switches of the service tab.
  const settings = useAdminList<ServiceSettings>(useCallback(signal => api.getSettings(signal).then(x => [x]), [api]), forbidden);
  const current = settings.items?.[0] ?? null;

  // Opening a tab re-reads what it shows, so a person who signed up or a switch another administrator changed
  // while this screen stayed open appears without reloading the page. The tabs whose component mounts on
  // opening (runtimes, OpenCode, Git providers, audit) already read on mount; the user list and the settings
  // live here. The rows shown stay while the re-read runs, and a read in flight is not started twice.
  const { refresh: refreshSettings } = settings;
  const strip = useTabStrip<HTMLElement>(tab);
  const opened = useRef(tab);
  useEffect(() => {
    if (opened.current === tab) return;
    opened.current = tab;
    // The audit tab's actor picker lists the users too.
    if ((tab === 'users' || tab === 'audit') && !usersReading.current) reloadUsers();
    if (tab === 'service') refreshSettings();
  }, [tab, reloadUsers, refreshSettings]);

  return <>
    <section className="page-head" aria-labelledby="admin-title">
      <h1 id="admin-title">{s.title}</h1>
      <HelpLink href={HELP[tab]} />
      <p className="notice-line">{s.noProjectAccess}</p>
    </section>
    <nav ref={strip} aria-label={s.tabs.label} className="tabs scroll-strip">
      {TABS.map(x => <button key={x} type="button" aria-current={tab === x ? 'page' : undefined} onClick={() => { setTab(x); onTab?.(x); }}>{s.tabs[x]}</button>)}
    </nav>
    <section className="section" aria-labelledby="admin-tab-title">
      <h2 id="admin-tab-title">{s.tabs[tab]}</h2>
      {tab === 'service' && current && <ServiceHealth tls={current.tls} recovery={current.self_recovery} />}
      {tab === 'service' && current && <div id="service-address" className="field">
        <span>{s.serviceAddress}: </span>
        {current.service_origin ? <><CopyText text={current.service_origin} id="service-address-value" /><small className="small">{s.serviceAddressHelp}</small></>
          : <small className="small">{s.serviceAddressLocal}</small>}
      </div>}
      {tab === 'service' && current?.service_origin && current.service_addresses.length > 1 && <ServiceAddresses addresses={current.service_addresses} />}
      {tab === 'users' && <AdminUsers api={api} me={me} users={users} onChanged={reloadUsers} onForbidden={forbidden} />}
      {tab === 'service' && <ServiceSwitches api={api} settings={current} error={settings.error} loading={settings.loading} reload={settings.reload} onSaved={settings.set} onForbidden={forbidden} />}
      {tab === 'service' && <RetentionPanel api={api} onForbidden={forbidden} />}
      {tab === 'runtimes' && <RuntimePathForm api={api} onForbidden={forbidden} />}
      {tab === 'opencode' && <OpenCodeSettings api={api} onForbidden={forbidden} />}
      {tab === 'providers' && <Providers api={api} onForbidden={forbidden} />}
      {tab === 'audit' && <AuditLog load={loadAudit} actors={actors} projectFilter onForbidden={forbidden} />}
    </section>
  </>;
}

// items stay as they were while a re-read runs (loading); refresh re-reads unless a read is already in flight.
function useAdminList<T>(load: (signal: AbortSignal) => Promise<T[]>, onForbidden: () => void) {
  const [items, setItems] = useState<T[] | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loading, setLoading] = useState(true);
  const [loads, setLoads] = useState(0);
  const reading = useRef(false);
  const loadRef = useRef(load);
  loadRef.current = load;
  useEffect(() => {
    const abort = new AbortController();
    reading.current = true;
    setLoading(true);
    loadRef.current(abort.signal).then(
      value => { setItems(value); setError(null); },
      e => {
        if (abort.signal.aborted) return;
        setError(describeError(e));
        if (e instanceof ApiError && e.status === 403) onForbidden();
      },
    ).finally(() => {
      if (abort.signal.aborted) return;
      reading.current = false;
      setLoading(false);
    });
    return () => { abort.abort(); reading.current = false; };
  }, [loads, onForbidden]);
  const reload = useCallback(() => setLoads(n => n + 1), []);
  const refresh = useCallback(() => { if (!reading.current) setLoads(n => n + 1); }, []);
  return { items, error, loading, reload, refresh, set: useCallback((value: T[]) => setItems(value), []) };
}

function ServiceSwitches({ api, settings, error, loading, reload, onSaved, onForbidden }: { api: Api; settings: ServiceSettings | null; error: ErrorText | null; loading: boolean; reload: () => void; onSaved: (v: ServiceSettings[]) => void; onForbidden: () => void }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<ErrorText | null>(null);
  const [done, setDone] = useState(false);
  const s = t.accounts.admin;
  if (error) return <LoadError error={error} prefix={s.settingsLoadFailed} onRetry={reload} retryLabel={s.reload} />;
  if (!settings) return <Skeleton label={s.loading} shape="block" />;
  function change(key: SwitchKey | 'schedule_skip_max_age_hours', value: boolean | number) {
    return update(key, { [key]: value });
  }
  async function update(key: string, patch: ServiceSettingsPatch) {
    setBusy(key);
    setSaveError(null);
    setDone(false);
    try {
      onSaved([await api.putSettings(patch)]);
      setDone(true);
      return true;
    } catch (e) {
      setSaveError(describeError(e));
      if (e instanceof ApiError && e.status === 403) onForbidden();
      return false;
    } finally {
      setBusy(null);
    }
  }
  const box = (key: SwitchKey, label: string, help: string) => <div className="field">
    <label className="inline"><input type="checkbox" id={`switch-${key.replaceAll('_', '-')}`} checked={settings[key] === true} disabled={busy !== null} aria-describedby={`switch-${key}-help`}
      onChange={e => void change(key, e.target.checked)} /> {label}{busy === key ? ` ${s.settingsSaving}` : ''}</label>
    <small id={`switch-${key}-help`} className="small">{help}</small>
  </div>;
  return <div aria-busy={loading}>
    {settings.agent_queue && <AgentQueuePanel queue={settings.agent_queue} busy={busy !== null || loading}
      refresh={reload} save={patch => update('agent_queue', patch)} />}
    <h3>{s.switches}</h3>
    {box('others_model_review', s.othersModelReview, s.othersModelReviewHelp)}
    {box('others_build_scripts', s.othersBuildScripts, s.othersBuildScriptsHelp)}
    {settings.schedule_skip_unchanged !== undefined && <>
      <h3>{s.scheduleSkip}</h3>
      {box('schedule_skip_unchanged', s.scheduleSkipUnchanged, s.scheduleSkipUnchangedHelp)}
      {settings.schedule_skip_max_age_hours !== undefined &&
        <MaxAge key={settings.schedule_skip_max_age_hours} hours={settings.schedule_skip_max_age_hours} busy={busy !== null} saving={busy === 'schedule_skip_max_age_hours'} onSave={h => void change('schedule_skip_max_age_hours', h)} />}
    </>}
    <div aria-live="polite">{done && <p role="status">{s.changed}</p>}</div>
    {saveError && <ErrorNote error={saveError} />}
  </div>;
}

type SwitchKey = 'others_model_review' | 'others_build_scripts' | 'schedule_skip_unchanged';

// The basis report's maximum age for skipping an unchanged scheduled run, in whole hours.
function MaxAge({ hours, busy, saving, onSave }: { hours: number; busy: boolean; saving: boolean; onSave: (hours: number) => void }) {
  const [value, setValue] = useState(String(hours));
  const [invalid, setInvalid] = useState(false);
  const s = t.accounts.admin;
  function submit(event: FormEvent) {
    event.preventDefault();
    const n = Number(value.trim());
    if (!/^[0-9]+$/.test(value.trim()) || n < 1 || n > 8760) { setInvalid(true); return; }
    setInvalid(false);
    onSave(n);
  }
  return <form className="field" onSubmit={submit}>
    <label>{s.scheduleSkipMaxAge}<input inputMode="numeric" value={value} onChange={e => setValue(e.target.value)} aria-invalid={invalid} aria-describedby="schedule-skip-max-age-help" /></label>
    <small id="schedule-skip-max-age-help" className="small">{s.scheduleSkipMaxAgeHelp}</small>
    {invalid && <p role="alert" className="error">{s.scheduleSkipMaxAgeInvalid}</p>}
    <button type="submit" disabled={busy} aria-busy={saving}>{saving ? s.settingsSaving : s.scheduleSkipMaxAgeSave}</button>
  </form>;
}

function AddProvider({ api, onAdded, onForbidden }: { api: Api; onAdded: () => void; onForbidden: () => void }) {
  const [host, setHost] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | ErrorText | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const s = t.accounts.admin;
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setDone(null);
    const value = host.trim();
    if (value === '') { setError(s.addProviderEmpty); return; }
    setBusy(true);
    setError(null);
    try {
      const before = await api.listAdminProviders();
      const added = await api.addProvider(value);
      setHost('');
      setDone(before.some(p => p.id === added.id) ? s.providerExisted(added.host) : s.providerAdded(added.host));
      onAdded();
    } catch (e) {
      setError(describeError(e));
      if (e instanceof ApiError && e.status === 403) onForbidden();
    } finally {
      setBusy(false);
    }
  }
  return <form className="panel form-grid" onSubmit={submit} noValidate aria-labelledby="add-provider-title">
    <h3 id="add-provider-title">{s.addProvider}</h3>
    <div className="field">
      <label htmlFor="add-provider-host">{s.addProviderHost}</label>
      <input id="add-provider-host" type="text" autoComplete="off" spellCheck={false} value={host} aria-describedby="add-provider-help" onChange={e => { setHost(e.target.value); setError(null); }} />
      <small id="add-provider-help" className="small">{s.addProviderHelp}</small>
    </div>
    <button id="add-provider-submit" type="submit" className="primary" disabled={busy} aria-busy={busy}>{busy ? s.addingProvider : s.addProviderSubmit}</button>
    <div aria-live="polite">{done && <p role="status">{done}</p>}</div>
    {typeof error === 'string' ? <p role="alert" className="error">{error}</p> : error && <ErrorNote error={error} />}
  </form>;
}

function Providers({ api, onForbidden }: { api: Api; onForbidden: () => void }) {
  const { items, error, reload } = useAdminList<AdminProvider>(signal => api.listAdminProviders(signal), onForbidden);
  const s = t.accounts.admin;
  return <>
    <AddProvider api={api} onAdded={reload} onForbidden={onForbidden} />
    <GitHubCredentials api={api} onForbidden={onForbidden} />
    {error && <LoadError error={error} prefix={s.providersLoadFailed} onRetry={reload} retryLabel={s.reload} />}
    {items === null && !error && <Skeleton label={s.loading} shape="table" />}
    {items?.length === 0 && <p>{s.providersEmpty}</p>}
    {items && items.length > 0 && <div className="table stack"><table role="table">
      <caption>{s.providersCaption}</caption>
      <thead role="rowgroup"><tr role="row">{s.providerColumns.map(c => <th key={c} scope="col" role="columnheader">{c}</th>)}</tr></thead>
      <tbody role="rowgroup">{items.map(p => <tr key={p.id} role="row">
        <td role="cell" data-label={s.providerColumns[0]}>{Object.hasOwn(s.providerKinds, p.kind) ? s.providerKinds[p.kind] : shorten(p.kind, 32)}</td>
        <td role="cell" data-label={s.providerColumns[1]}>{p.host}</td>
        <td role="cell" data-label={s.providerColumns[2]}>{p.api_url ?? s.apiDefault}</td>
        <td role="cell" data-label={s.providerColumns[3]}><code>{p.id}</code></td>
      </tr>)}</tbody>
    </table></div>}
  </>;
}

const ADDRESS_ORDER: readonly ServiceAddressKind[] = ['configured', 'lan', 'vpn', 'name', 'this_machine'];

// Every address the service answers on, grouped by the network that reaches it.
function ServiceAddresses({ addresses }: { addresses: ServiceAddress[] }) {
  const s = t.accounts.admin;
  return <div id="service-addresses" className="field">
    <span>{s.serviceAddresses}</span>
    <dl>
      {ADDRESS_ORDER.filter(k => addresses.some(a => a.kind === k)).map(k => <div key={k}>
        <dt>{s.addressKinds[k]}</dt>
        {addresses.filter(a => a.kind === k).map(a => <dd key={a.origin}><CopyText text={a.origin} /></dd>)}
      </div>)}
    </dl>
    <small className="small">{s.serviceAddressesHelp}</small>
  </div>;
}
