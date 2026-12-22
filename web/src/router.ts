import { readDeepLink } from './deepLink';

// Hash routes for every screen, without a router library: the server always serves the same
// index.html, so the fragment carries the screen and needs no server change.
//
//   #/projects                                   the project list
//   #/projects/<id>[/runs|/trend|/checklist|/members|/audit|/manage] a project and one of its tabs (default: analysis)
//   #/projects/<id>/runs/<run>[/compare/<run>]   one run and its report (optionally against a chosen base)
//   …/runs/<run>[/compare/<run>]/findings/<finding>  the same report opened at one finding
//   …/runs/<run>[/compare/<run>]/comparison           the same report opened at its comparison
//   #/tools  #/doctor  #/account  #/admin[/<tab>]
//
// The link `codeye up` prints (#project=ID&run=ID, after the one-time #launch=…) still opens its
// run: it is read here and replaced by the canonical route once the session controller has taken
// the launch token out of the address (a fragment that still holds launch= is left to it).

export const PROJECT_TABS = ['run', 'runs', 'trend', 'checklist', 'members', 'audit', 'manage'] as const;
export type ProjectTab = (typeof PROJECT_TABS)[number];
export const ADMIN_TABS = ['users', 'service', 'runtimes', 'opencode', 'providers', 'audit'] as const;
export type AdminRouteTab = (typeof ADMIN_TABS)[number];

export type Route =
  | { view: 'projects' }
  | { view: 'project'; projectId: string; tab: ProjectTab }
  | { view: 'run'; projectId: string; runId: string; baseline: string | null; finding?: string; comparison?: true }
  | { view: 'tools' }
  | { view: 'doctor' }
  | { view: 'account' }
  | { view: 'admin'; tab: AdminRouteTab };

// Route IDs are opaque to the client (the server decides access); only a safe alphabet is taken.
const ID = /^[A-Za-z0-9-]{1,64}$/;
// Finding IDs of a report (fnd_…, review_s002_investigate_1): the report decides whether one exists.
const FINDING_ID = /^[A-Za-z0-9_.:-]{1,200}$/;
const PROJECTS: Route = { view: 'projects' };

function isTab<T extends string>(tabs: readonly T[], value: string | undefined): value is T {
  return value !== undefined && (tabs as readonly string[]).includes(value);
}

export function parseRoute(hash: string): Route {
  const raw = hash.startsWith('#') ? hash.slice(1) : hash;
  if (raw.includes('=')) {
    // The older link form: #project=ID&run=ID (canonical UUIDs only).
    const link = readDeepLink(`#${raw}`);
    if (link.project === null) return PROJECTS;
    return link.run === null ? { view: 'project', projectId: link.project, tab: 'run' } : { view: 'run', projectId: link.project, runId: link.run, baseline: null };
  }
  const parts = raw.replace(/^\/+/, '').split('/').filter(p => p !== '').map(p => {
    try { return decodeURIComponent(p); } catch { return ''; }
  });
  const [head, id, sub, runId, ...rest] = parts;
  switch (head) {
    case 'tools': return { view: 'tools' };
    case 'doctor': return { view: 'doctor' };
    case 'account': return { view: 'account' };
    case 'admin': return { view: 'admin', tab: isTab(ADMIN_TABS, id) ? id : 'users' };
    case 'projects':
      if (id === undefined || !ID.test(id)) return PROJECTS;
      if (sub === 'runs' && runId !== undefined && ID.test(runId)) {
        const compared = rest[0] === 'compare' && rest[1] !== undefined && ID.test(rest[1]);
        const baseline = compared ? rest[1]! : null;
        const [kind, finding] = compared ? rest.slice(2) : rest;
        const run: Route = { view: 'run', projectId: id, runId, baseline };
        if (kind === 'comparison' && finding === undefined) return { ...run, comparison: true };
        return kind === 'findings' && finding !== undefined && FINDING_ID.test(finding) ? { ...run, finding } : run;
      }
      return { view: 'project', projectId: id, tab: isTab(PROJECT_TABS, sub) ? sub : 'run' };
  }
  return PROJECTS;
}

export function formatRoute(route: Route): string {
  const e = encodeURIComponent;
  switch (route.view) {
    case 'projects': return '#/projects';
    case 'project': return `#/projects/${e(route.projectId)}${route.tab === 'run' ? '' : `/${route.tab}`}`;
    case 'run': return `#/projects/${e(route.projectId)}/runs/${e(route.runId)}${route.baseline ? `/compare/${e(route.baseline)}` : ''}${route.finding ? `/findings/${e(route.finding)}` : route.comparison ? '/comparison' : ''}`;
    case 'admin': return route.tab === 'users' ? '#/admin' : `#/admin/${route.tab}`;
    default: return `#/${route.view}`;
  }
}

// Which screen a route shows. Keyboard focus moves to the new screen's heading when this changes;
// switching a tab inside a screen keeps the focus on the tab the user chose.
export function screenKey(route: Route): string {
  switch (route.view) {
    case 'project': return `project:${route.projectId}`;
    case 'run': return `run:${route.projectId}:${route.runId}`;
    default: return route.view;
  }
}

export type RouterWindow = {
  location: Pick<Location, 'hash' | 'pathname' | 'search'>;
  history: Pick<History, 'pushState' | 'replaceState' | 'state'>;
  addEventListener(type: 'popstate' | 'hashchange', listener: () => void): void;
  removeEventListener(type: 'popstate' | 'hashchange', listener: () => void): void;
};

export type Router = {
  getRoute(): Route;
  subscribe(listener: () => void): () => void;
  // Push a history entry (Back returns here); replace for corrections that are not a step.
  navigate(route: Route, options?: { replace?: boolean }): void;
  href(route: Route): string;
};

export function createRouter(win: RouterWindow = window): Router {
  const listeners = new Set<() => void>();
  let cachedHash: string | null = null;
  let cached: Route = PROJECTS;
  // Back and Forward fire popstate and (for a fragment) hashchange: subscribers hear one change.
  let announced: string | null = null;
  const notify = () => {
    const now = win.location.hash;
    if (now === announced) return;
    announced = now;
    listeners.forEach(l => l());
  };
  const url = (hash: string) => win.location.pathname + win.location.search + hash;
  // An older link or a non-canonical spelling becomes the canonical route in place (no new entry).
  // A fragment that still carries the launch token is the session controller's to clear.
  function canonicalize() {
    const hash = win.location.hash;
    if (hash === '' || hash === '#' || new URLSearchParams(hash.slice(1)).has('launch')) return;
    const canonical = formatRoute(parseRoute(hash));
    if (canonical !== hash) win.history.replaceState(win.history.state, '', url(canonical));
  }
  canonicalize();
  const onChange = () => { canonicalize(); notify(); };
  return {
    getRoute() {
      const hash = win.location.hash;
      if (hash !== cachedHash) {
        const next = parseRoute(hash);
        // Same screen, same object: React sees no change for an equivalent spelling.
        if (cachedHash === null || formatRoute(next) !== formatRoute(cached)) cached = next;
        cachedHash = hash;
      }
      return cached;
    },
    subscribe(listener) {
      if (listeners.size === 0) {
        announced = win.location.hash;
        win.addEventListener('popstate', onChange);
        win.addEventListener('hashchange', onChange);
      }
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
          win.removeEventListener('popstate', onChange);
          win.removeEventListener('hashchange', onChange);
        }
      };
    },
    navigate(route, options = {}) {
      const hash = formatRoute(route);
      if (hash === win.location.hash) return;
      if (options.replace) win.history.replaceState(win.history.state, '', url(hash));
      else win.history.pushState(null, '', url(hash));
      // pushState and replaceState fire no event of their own.
      notify();
    },
    href: formatRoute,
  };
}
