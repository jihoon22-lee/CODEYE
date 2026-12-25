import { ProjectDeletions } from './ProjectDeletions';
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ErrorNote, LoadError, Skeleton } from './LoadState';
import { retryable, ApiError, type Api, type Project, type ProjectDeletion, type ProjectFilter, type ProjectPage, type Provider, type Setup, type SourceRoot } from './api';
import { QuickStart } from './QuickStart';
import { describeError, formatClock, formatInstant, isTerminalRun, roleLabel, runStatusText, shorten, type ErrorText } from './format';
import { createPoller, type Poller } from './poller';
import { LastReportLink, ProjectActivity } from './StageView';
import type { Idempotency } from './idempotency';
import { ko as t } from './locales/ko';
import { ProjectForm } from './ProjectForm';
import { useTabStrip } from './scrollStrip';
import { PROJECT_TABS, type ProjectTab, type Route, type Router } from './router';

// Open just the selected project tab. The list and registration form
// are available before the run, report and management screens are fetched.
const RunPanel = lazy(() => import('./RunPanel').then(m => ({ default: m.RunPanel })));
const SchedulePanel = lazy(() => import('./SchedulePanel').then(m => ({ default: m.SchedulePanel })));
const MembersPanel = lazy(() => import('./MembersPanel').then(m => ({ default: m.MembersPanel })));
const ProjectAudit = lazy(() => import('./ProjectAudit').then(m => ({ default: m.ProjectAudit })));
const RunHistory = lazy(() => import('./RunHistory').then(m => ({ default: m.RunHistory })));
const ProjectSettings = lazy(() => import('./ProjectSettings').then(m => ({ default: m.ProjectSettings })));
const ProjectTrend = lazy(() => import('./ProjectTrend').then(m => ({ default: m.ProjectTrend })));
const ProjectChecklist = lazy(() => import('./ProjectChecklist').then(m => ({ default: m.ProjectChecklist })));

// What the address says about the project screen (router.ts): the open project, its tab, the run
// shown and the comparison base of that run's report.
// finding: the report finding the address opens the run's report at (a run route only).
// comparison: the run's report opens at its comparison with the baseline (the trend's links).
export type ProjectRoute = { projectId: string | null; tab: ProjectTab; runId: string | null; baseline: string | null; finding?: string | null; comparison?: boolean };

type Props = {
  api: Api; userId: string; isAdmin?: boolean; idempotency: Idempotency; route: ProjectRoute; router: Pick<Router, 'href'>;
  navigate: (route: Route, options?: { replace?: boolean }) => void; claimReportLanding?: (runId: string) => boolean;
};

type Lookup<T> = { loading: boolean; items: T[]; error: ErrorText | null };
const initial = { loading: true, items: [], error: null };

function useLookup<T>(load: (signal: AbortSignal) => Promise<T[]>): Lookup<T> {
  const [state, setState] = useState<Lookup<T>>(initial);
  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).then(
      items => setState({ loading: false, items, error: null }),
      error => { if (!controller.signal.aborted) setState({ loading: false, items: [], error: describeError(error) }); },
    );
    return () => controller.abort();
  }, [load]);
  return state;
}

export function describeSource(project: Project, roots: SourceRoot[], providers: Provider[]): string {
  const s = project.source;
  if (s.kind === 'local') {
    const root = roots.find(r => r.id === s.source_root_id)?.label ?? t.projects.unknownRoot;
    return t.projects.localSource(root, s.relative_path);
  }
  const host = providers.find(p => p.id === s.provider_id)?.host ?? t.projects.unknownProvider;
  return t.projects.gitSource(host, s.repository_url, s.branch);
}

// A project needs polling while its representative run is not terminal. Servers without
// `activity` only expose last_run, which is the fallback.
export function hasActiveRun(p: Project): boolean {
  const status = p.activity ? p.activity.run?.status : p.last_run?.status;
  return status !== undefined && !isTerminalRun(status) || (p.activity?.other_active_runs ?? 0) > 0;
}

// Replace first-page entries with fresh values. The fresh first page covers the list up to its
// last entry, so an earlier entry it no longer holds is gone (deleted, archived or renamed past
// the filter elsewhere) and leaves; entries loaded by "more" beyond that point stay. A first page
// without a next cursor is the whole list.
export function mergeFirstPage(prev: Project[], first: Project[], complete = false): Project[] {
  if (complete) return first;
  const ids = new Set(first.map(p => p.id));
  const covered = Math.max(-1, ...first.map(p => prev.findIndex(x => x.id === p.id)));
  return [...first, ...prev.filter((p, i) => !ids.has(p.id) && i > covered)];
}

// The project the address names: from the list when it is there, else read by its ID (a later
// page, an archived or filtered-out project, a shared link). null while loading; 'missing' when
// the server says there is no such project for this user (404, the same for no access).
type Opened = { id: string; project: Project | null; missing: boolean; error: ErrorText | null };

export function ProjectsView({ api, userId, isAdmin = false, idempotency, route, router, navigate, claimReportLanding }: Props) {
  const roots = useLookup<SourceRoot>(useCallback(signal => api.listSourceRoots(signal), [api]));
  const providers = useLookup<Provider>(useCallback(signal => api.listProviders(signal), [api]));
  // What this service offers the user: the one-field start and the improvement hints use it.
  const setupLookup = useLookup<Setup>(useCallback(signal => api.getSetup(signal).then(s => [s]), [api]));
  const setup = setupLookup.items[0] ?? null;
  const [projects, setProjects] = useState<Project[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<ErrorText | null>(null);
  const [lastOk, setLastOk] = useState<Date | null>(null);
  const [reloads, setReloads] = useState(0);
  // The list filters: what is typed, and what was last asked of the server (after a short pause).
  const [nameInput, setNameInput] = useState('');
  const [filter, setFilter] = useState<ProjectFilter>({});
  const [deleted, setDeleted] = useState<ProjectDeletion | null>(null);
  // The project just registered with the full form: its screen says so once.
  const [registered, setRegistered] = useState<string | null>(null);
  const latest = useRef<Project[]>([]);
  const poller = useRef<Poller<ProjectPage> | null>(null);
  const firstCursor = useRef(false);
  const selectedId = route.projectId;

  useEffect(() => {
    if ((filter.name ?? '') === nameInput.trim()) return;
    const id = setTimeout(() => setFilter(f => ({ ...f, name: nameInput.trim() })), 300);
    return () => clearTimeout(id);
  }, [nameInput, filter.name]);

  const commit = useCallback((next: Project[]) => { latest.current = next; setProjects(next); }, []);
  // Start (or fetch now) after a run was accepted or changed state; no-op before the first poller exists.
  const wake = useCallback(() => {
    const p = poller.current;
    if (!p) return;
    if (p.isRunning()) p.refresh(); else p.start();
  }, []);

  // Polls the first page. Polling stops once no project has a non-terminal run (nothing can change
  // without a user action) and is restarted by wake(), loadMore() and project creation.
  useEffect(() => {
    latest.current = [];
    firstCursor.current = false;
    setProjects([]);
    setLoading(true);
    setError(null);
    const p = createPoller<ProjectPage>({
      fetch: signal => api.listProjects(null, signal, filter),
      onData: page => {
        commit(mergeFirstPage(latest.current, page.items, page.next_cursor === null));
        if (!firstCursor.current) { firstCursor.current = true; setCursor(page.next_cursor); }
        setLoading(false);
        setError(null);
        setLastOk(new Date());
      },
      onError: e => { setError(describeError(e)); setLoading(false); },
      done: () => !latest.current.some(hasActiveRun),
      retryable,
    });
    poller.current = p;
    p.start();
    return () => { p.stop(); poller.current = null; };
  }, [api, reloads, commit, filter]);

  async function loadMore() {
    if (!cursor || loading) return;
    setLoading(true);
    try {
      const page = await api.listProjects(cursor, undefined, filter);
      commit([...latest.current, ...page.items.filter(item => !latest.current.some(p => p.id === item.id))]);
      setCursor(page.next_cursor);
      setError(null);
      if (page.items.some(hasActiveRun)) wake();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setLoading(false);
    }
  }

  // The opened project is read again whenever it is opened, so a project changed or deleted
  // elsewhere (another tab, another member) does not open from a stale list entry. A fresh copy
  // replaces the list entry; a 404 removes it.
  const listed = projects.find(p => p.id === selectedId) ?? null;
  const [opened, setOpened] = useState<Opened | null>(null);
  const [openReads, setOpenReads] = useState(0);
  useEffect(() => {
    if (selectedId === null) return;
    const controller = new AbortController();
    setOpened(o => (o?.id === selectedId ? { ...o, error: null } : { id: selectedId, project: null, missing: false, error: null }));
    api.getProject(selectedId, controller.signal).then(
      project => {
        setOpened({ id: selectedId, project, missing: false, error: null });
        if (latest.current.some(p => p.id === project.id)) commit(latest.current.map(p => (p.id === project.id ? project : p)));
      },
      e => {
        if (controller.signal.aborted) return;
        const missing = e instanceof ApiError && e.kind === 'http' && e.status === 404;
        if (missing) commit(latest.current.filter(p => p.id !== selectedId));
        setOpened({ id: selectedId, project: null, missing, error: missing ? null : describeError(e) });
      },
    );
    return () => controller.abort();
  }, [api, selectedId, openReads, commit]);
  const selected = (opened?.id === selectedId && opened.missing) ? null : listed ?? (opened?.id === selectedId ? opened.project : null);
  // A changed project (rename, archive) replaces its list entry and the opened copy. One that no
  // longer matches the list's filter (archived from the default list, renamed past the name filter)
  // leaves the list, as the server's next page would leave it out; its screen stays open.
  const changed = useCallback((project: Project) => {
    const name = (filter.name ?? '').toLowerCase();
    const fits = (filter.archived === true) === (project.archived_at != null) && (name === '' || project.name.toLowerCase().includes(name));
    commit(fits ? latest.current.map(p => (p.id === project.id ? project : p)) : latest.current.filter(p => p.id !== project.id));
    setOpened({ id: project.id, project, missing: false, error: null });
    wake();
  }, [commit, wake, filter]);
  const removed = useCallback((d: ProjectDeletion) => {
    commit(latest.current.filter(p => p.id !== d.project_id));
    setOpened(null);
    setDeleted(d);
    navigate({ view: 'projects' }, { replace: true });
  }, [commit, navigate]);

  const p = t.projects;
  const l = t.projectList;
  useEffect(() => { if (selected === null) document.title = t.pageTitle(p.title); }, [selected, p.title]);
  const open = (id: string) => { setDeleted(null); setRegistered(null); navigate({ view: 'project', projectId: id, tab: 'run' }); };
  // Every user starts with the one-field start; the projects are listed under it.
  const created = (project: Project) => { commit([project, ...latest.current.filter(x => x.id !== project.id)]); open(project.id); setRegistered(project.id); };
  const filtered = (filter.name ?? '') !== '' || filter.archived === true;
  const list = <section className="section list-panel" aria-labelledby="list-title">
    <h2 id="list-title">{filter.archived ? l.archivedTitle : p.listTitle}</h2>
    <div className="project-list-content">
      <div className="project-filters" role="search">
        <label className="field"><span className="visually-hidden">{l.filterLabel}</span>
          <input type="search" value={nameInput} placeholder={l.filterPlaceholder} maxLength={200} onChange={e => setNameInput(e.target.value)} />
        </label>
        <label className="check"><input type="checkbox" checked={filter.archived === true} onChange={e => setFilter(f => ({ ...f, archived: e.target.checked }))} /> {l.archivedToggle}</label>
      </div>
      {error && <LoadError error={error} prefix={p.loadFailed} onRetry={() => setReloads(n => n + 1)} retryLabel={p.reload}>{projects.length > 0 && lastOk && <p className="small">{t.stages.listPollError} {t.stages.lastConfirmed(formatClock(lastOk))}</p>}</LoadError>}
      <div aria-live="polite" aria-busy={loading}>
        {loading && projects.length === 0 ? <Skeleton label={p.loading} live={false} />
          : projects.length === 0 && !error ? <p className="small">{filter.archived && !filter.name ? l.archivedEmpty : filtered ? l.noMatch : p.listEmpty}</p> : null}
      </div>
      <ul className="plain projects">
        {projects.map(project => {
          const summary = describeSource(project, roots.items, providers.items);
          return <li key={project.id}>
            <button type="button" className="item" onClick={() => open(project.id)}>
              <strong>{project.name === '' ? shorten(summary, 60) : project.name}</strong>
              {project.archived_at && <span className="badge">{l.archivedBadge}</span>}
              {project.name !== '' && <span className="small">{summary}</span>}
            </button>
            <ProjectActivity project={project} />
            <LastReportLink project={project} href={runId => router.href({ view: 'run', projectId: project.id, runId, baseline: null })} />
          </li>;
        })}
      </ul>
      {cursor && <div className="actions"><button type="button" onClick={loadMore} disabled={loading}>{p.loadMore}</button></div>}
    </div>
  </section>;
  const create = <section className="section start-panel" aria-labelledby="create-title">
    <h2 id="create-title" className="visually-hidden">{p.createTitle}</h2>
    {(roots.error || providers.error) && <p role="alert" className="error">{p.lookupFailed} {(roots.error ?? providers.error)!.message}</p>}
    <QuickStart api={api} userId={userId} idempotency={idempotency} setup={setup} providers={providers.items} isAdmin={isAdmin}
      projectHref={(id, manage) => router.href({ view: 'project', projectId: id, tab: manage ? 'manage' : 'run' })}
      onStarted={(project, run) => {
        commit([project, ...latest.current.filter(x => x.id !== project.id)]);
        navigate({ view: 'run', projectId: project.id, runId: run, baseline: null });
        wake();
      }} />
    <details><summary>{p.otherForm}</summary><ProjectForm api={api} providers={providers.items} onCreated={created} /></details>
  </section>;
  const missing = selectedId !== null && selected === null && opened?.id === selectedId && opened.missing;
  const unreadable = selectedId !== null && selected === null && opened?.id === selectedId && opened.error !== null ? opened.error : null;
  const screenHeading = route.runId ? `run:${selectedId}:${route.runId}` : `project:${selectedId}`;
  // The project list is the only screen with the register form and the list; a project or run
  // screen shows that project alone (the list keeps polling underneath for the activity it shows).
  if (selectedId === null) return <>
    <section className="page-head" aria-labelledby="projects-title">
      <h1 id="projects-title">{p.title}</h1>
      <a className="help-link small" href={t.help.projects} target="_blank" rel="noopener noreferrer">{t.help.label}</a>
    </section>
    <ProjectDeletions api={api} requested={deleted} />
    {create}
    {list}
  </>;
  const back = [{ label: p.title, href: router.href({ view: 'projects' }) }];
  return <div className="project-screen">
    {selected ? <ProjectDetail key={selected.id} api={api} userId={userId} isAdmin={isAdmin} project={selected} idempotency={idempotency} onRunChange={wake}
      source={describeSource(selected, roots.items, providers.items)} setup={setup} route={route} router={router} navigate={navigate}
      onChanged={changed} onDeleted={removed} claimReportLanding={claimReportLanding} registered={registered === selected.id} />
      : missing ? <section className="project-head" aria-labelledby="detail-title">
        <Breadcrumbs items={back} />
        <h1 id="detail-title" data-screen-heading={screenHeading}>{l.notFound}</h1>
        <p><a href={router.href({ view: 'projects' })}>{l.backToList}</a></p>
      </section>
      : unreadable ? <section className="project-head" aria-labelledby="detail-title">
        <Breadcrumbs items={back} />
        <h1 id="detail-title" data-screen-heading={screenHeading}>{l.loadFailedTitle}</h1>
        <ErrorNote error={unreadable} />
        <div className="actions"><button type="button" onClick={() => setOpenReads(n => n + 1)}>{p.reload}</button></div>
        <p><a href={router.href({ view: 'projects' })}>{l.backToList}</a></p>
      </section>
      : <><Breadcrumbs items={back} /><section className="project-head"><Skeleton label={p.loading} shape="block" /></section></>}
  </div>;
}

// Where the screen sits: the project list, the project, and for a run the project's run history.
// The last entry is the screen itself.
export function Breadcrumbs({ items }: { items: { label: string; href?: string }[] }) {
  return <nav aria-label={t.nav.breadcrumb} className="crumbs">
    <ol>{items.map((c, i) => <li key={i}>{c.href ? <a href={c.href}>{c.label}</a> : <span aria-current="page">{c.label}</span>}</li>)}</ol>
  </nav>;
}

// The full address of one finding, to paste anywhere (the hash route on this page's own URL).
function findingAddress(hash: string): string {
  return window.location.origin + window.location.pathname + window.location.search + hash;
}

function ProjectDetail({ api, userId, isAdmin, project, idempotency, source, onRunChange, setup, route, router, navigate, onChanged, onDeleted, claimReportLanding, registered = false }: {
  api: Api; userId: string; isAdmin: boolean; project: Project; idempotency: Idempotency; source: string; onRunChange: () => void; setup: Setup | null;
  route: ProjectRoute; router: Pick<Router, 'href'>; navigate: Props['navigate'];
  onChanged: (project: Project) => void; onDeleted: (d: ProjectDeletion) => void; claimReportLanding?: (runId: string) => boolean; registered?: boolean;
}) {
  // The run shown: the one the address names, else the project's latest.
  const openRun = route.runId ?? project.last_run?.id ?? null;
  // The audit and management tabs exist only for the owner and managers; a lost role falls back to the run tab.
  const tabs: ProjectTab[] = project.can_manage ? [...PROJECT_TABS] : ['run', 'runs', 'trend', 'checklist', 'members'];
  const tab = tabs.includes(route.tab) ? route.tab : 'run';
  const p = t.projects;
  const status = Object.hasOwn(p.sourceStatuses, project.source_status) ? p.sourceStatuses[project.source_status] : p.sourceStatusUnknown;
  const title = project.name === '' ? shorten(source, 60) : project.name;
  const go = (next: ProjectTab) => navigate({ view: 'project', projectId: project.id, tab: next });
  const openRunRoute = (runId: string) => navigate({ view: 'run', projectId: project.id, runId, baseline: null });
  // The run screen (an address naming a run) shows that run alone: the tabs fold into the breadcrumb.
  const runScreen = route.runId !== null;
  const strip = useTabStrip<HTMLElement>(`${runScreen}:${tab}`);
  // The header holds the project's primary action; the run panel puts its start buttons there.
  const [actions, setActions] = useState<HTMLDivElement | null>(null);
  // When the open run was requested (from the run panel's reading of it): the breadcrumb names it so.
  const [settingsRow, setSettingsRow] = useState<HTMLDivElement | null>(null);
  const [runAt, setRunAt] = useState<{ id: string; at: string } | null>(null);
  // From another tab the header's action leads to the analysis tab and its start button.
  const [toStart, setToStart] = useState(false);
  // A request only belongs to this visit, even if the lazy tab is slow to load.
  useEffect(() => { if (tab !== 'run') setToStart(false); }, [tab]);
  const focusDone = useCallback(() => setToStart(false), []);
  const canStart = project.can_run && project.archived_at == null;
  // A layout effect, so that the open run's passive effect (which sets "분석 중 42% · name") runs after it.
  useLayoutEffect(() => { document.title = t.pageTitle(title); }, [title]);
  // Gaps a reader must know stay in view; "not read yet" is a detail.
  const quiet = new Set(['source_access_unverified']);
  const gapText = (gap: string) => Object.hasOwn(p.gapLabels, gap) ? p.gapLabels[gap] : shorten(gap, 80);
  const loud = project.capability_gaps.filter(gap => !quiet.has(gap));
  const soft = project.capability_gaps.filter(gap => quiet.has(gap));
  const crumbs = [
    { label: p.title, href: router.href({ view: 'projects' }) },
    ...(runScreen ? [
      { label: title, href: router.href({ view: 'project', projectId: project.id, tab: 'run' }) },
      { label: t.accounts.tabs.runs, href: router.href({ view: 'project', projectId: project.id, tab: 'runs' }) },
      { label: runAt?.id === route.runId ? p.runCrumb(new Date(runAt.at), new Date()) : p.runCrumbLoading },
    ] : [{ label: title }]),
  ];
  return <>
    <section className="project-head" aria-labelledby="detail-title">
      <Breadcrumbs items={crumbs} />
      <div className="detail-head">
        <div>
          <h1 id="detail-title" data-screen-heading={`project:${project.id}`}>{title}{project.archived_at && <> <span className="badge">{t.projectList.archivedBadge}</span></>}</h1>
          <p className="small">{source} · {t.accounts.members.myRoleLabel} {roleLabel(project.role)}</p>
        </div>
        <div className="actions project-actions" ref={setActions}>
          {tab !== 'run' && canStart && <button type="button" className="primary" onClick={() => { go('run'); setToStart(true); }}>{p.toStart}</button>}
        </div>
      </div>
      {registered && <p role="status">{p.created}</p>}
      {project.archived_at && <p className="notice">{t.projectManage.archived(formatInstant(project.archived_at))}</p>}
      {loud.length > 0 && <div className="notice"><h2 className="visually-hidden">{p.gaps}</h2><ul className="plain">{loud.map(gap => <li key={gap}>{gapText(gap)}</li>)}</ul></div>}
      {tab === 'run' && project.last_run && openRun !== project.last_run.id && <div className="actions">
        <p className="small">{p.lastRunHint(runStatusText(project.last_run.status))}</p>
        <button type="button" onClick={() => navigate({ view: 'project', projectId: project.id, tab: 'run' })}>{p.lastRunOpen}</button>
      </div>}
      <div className="disclosure-row" ref={setSettingsRow}>
      <details className="disclosure">
        <summary>{p.details}</summary>
        <dl>
          <dt>{p.sourceLabel}</dt><dd>{source}{project.owner_personal_token && <><br /><span className="small">{p.ownerPersonalToken}</span></>}</dd>
          <dt>{p.sourceStatus}</dt><dd>{status}</dd>
          <dt>{p.projectId}</dt><dd><code>{project.id}</code></dd>
          <dt>{p.revisionLabel}</dt><dd>{project.revision}</dd>
          <dt>{t.accounts.members.myRoleLabel}</dt><dd>{roleLabel(project.role)}</dd>
        </dl>
        {soft.length > 0 && <ul className="small">{soft.map(gap => <li key={gap}>{gapText(gap)}</li>)}</ul>}
      </details>
      </div>
    </section>
    {!runScreen && <nav ref={strip} aria-label={t.accounts.tabs.label} className="tabs scroll-strip">
      {tabs.map(x => <button key={x} type="button" aria-current={tab === x ? 'page' : undefined} onClick={() => go(x)}>{t.accounts.tabs[x]}</button>)}
    </nav>}
    <Suspense key={tab} fallback={<Skeleton label={t.projects.loading} shape="block" />}>
      {tab === 'run' && <>
        <RunPanel focusStart={toStart ? focusDone : undefined} api={api} userId={userId} isAdmin={isAdmin} project={project} idempotency={idempotency} openRunId={openRun} onRunChange={onRunChange} setup={setup}
          claimReportLanding={claimReportLanding} onOpenRun={openRunRoute} baseline={route.runId ? route.baseline : null}
          finding={route.runId ? { runId: route.runId, id: route.finding ?? null } : null} comparisonRunId={route.runId && route.comparison ? route.runId : null}
          findingHref={(runId, finding) => findingAddress(router.href({ view: 'run', projectId: project.id, runId, baseline: runId === route.runId ? route.baseline : null, finding }))} actionsTarget={actions} runScreen={runScreen} settingsTarget={settingsRow} onRunTime={(id, at) => setRunAt(r => (r?.id === id && r.at === at ? r : { id, at }))}
          onBaseline={route.runId ? baseline => navigate({ view: 'run', projectId: project.id, runId: route.runId!, baseline, ...(route.finding ? { finding: route.finding } : {}) }, { replace: true }) : undefined} />
        {!runScreen && <SchedulePanel api={api} projectId={project.id} archived={project.archived_at != null} project={project} setup={setup} isAdmin={isAdmin} />}
      </>}
      {tab === 'runs' && <RunHistory api={api} projectId={project.id} openRunId={route.runId ?? project.last_run?.id ?? null} href={runId => router.href({ view: 'run', projectId: project.id, runId, baseline: null })} />}
      {tab === 'trend' && <ProjectTrend api={api} projectId={project.id} href={runId => router.href({ view: 'run', projectId: project.id, runId, baseline: null })}
          compareHref={(runId, baseline) => router.href({ view: 'run', projectId: project.id, runId, baseline, comparison: true })} />}
      {tab === 'checklist' && <ProjectChecklist key={project.id} api={api} project={project} runHref={runId => router.href({ view: 'run', projectId: project.id, runId, baseline: null })} onForbidden={onRunChange} />}
      {tab === 'members' && <MembersPanel api={api} project={project} me={userId} onAccessChange={onRunChange} />}
      {tab === 'audit' && <ProjectAudit api={api} projectId={project.id} onForbidden={onRunChange} />}
      {tab === 'manage' && <ProjectSettings api={api} project={project} setup={setup} onChanged={onChanged} onDeleted={onDeleted} onForbidden={onRunChange} />}
    </Suspense>
  </>;
}
