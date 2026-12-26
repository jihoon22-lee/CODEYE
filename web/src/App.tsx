import { lazy, Suspense, useCallback, useEffect, useId, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { personName } from './accounts';
import type { Api } from './api';
import { ErrorBoundary } from './ErrorBoundary';
import { Skeleton } from './LoadState';
import { DoctorView } from './LazyDoctor';
import type { Idempotency } from './idempotency';
import { CopyText } from './CopyText';
import { ko as t } from './locales/ko';
import { Mark } from './Mark';
import { PasswordForm } from './PasswordForm';
import { GitTokens } from './GitTokens';
import { ProjectsView } from './ProjectsView';
import { createRouter, screenKey, type Route, type Router } from './router';
import type { SessionController, SessionState } from './session';
import { SignInForm } from './SignInForm';
import { ThemeChoiceField } from './theme';

const AdminView = lazy(() => import('./AdminView').then(m => ({ default: m.AdminView })));
const ToolsView = lazy(() => import('./ToolsView').then(m => ({ default: m.ToolsView })));

type View = 'projects' | 'tools' | 'doctor' | 'account' | 'admin';
type Props = { api: Api; controller: SessionController; idempotency: Idempotency; router?: Router };
type Authenticated = Extract<SessionState, { status: 'authenticated' }>;

function viewOf(route: Route): View {
  return route.view === 'project' || route.view === 'run' ? 'projects' : route.view;
}

export function App({ api, controller, idempotency, router: given }: Props) {
  const router = useMemo(() => given ?? createRouter(), [given]);
  const session = useSyncExternalStore(controller.subscribe, controller.getState);
  const route = useSyncExternalStore(router.subscribe, router.getRoute);
  const view = viewOf(route);
  const [passwordSet, setPasswordSet] = useState(false);
  // A run opened by the address the page loaded with (a shared link, `codeye up`) brings its
  // report into view once, unless the user acts first.
  const pendingReport = useRef(route.view === 'run' ? route.runId : null);
  const dismissReportLanding = () => { pendingReport.current = null; };
  const claimReportLanding = useCallback((runId: string) => {
    if (runId !== pendingReport.current) return false;
    pendingReport.current = null;
    return document.activeElement === document.body;
  }, []);
  // Focus follows the screen: the first screen of the page keeps the browser's focus; after
  // every later screen change the new screen's heading takes it once. Project and run screens
  // mark their heading (data-screen-heading, which may appear only after loading); the others use
  // their first heading.
  const screen = screenKey(route);
  const shownScreen = useRef(screen);
  const focusFor = useRef<string | null>(null);
  if (shownScreen.current !== screen) {
    shownScreen.current = screen;
    focusFor.current = screen;
  }
  useEffect(() => {
    const main = document.getElementById('main');
    if (focusFor.current !== screen || !main) return;
    const marked = route.view === 'project' || route.view === 'run';
    const find = () => marked
      ? Array.from(main.querySelectorAll<HTMLElement>('[data-screen-heading]')).find(el => el.dataset.screenHeading === screen)
      : main.querySelector<HTMLElement>('h1, h2') ?? undefined;
    const apply = (el: HTMLElement) => {
      focusFor.current = null;
      if (!el.hasAttribute('tabindex')) el.tabIndex = -1;
      el.focus({ preventScroll: true });
      el.scrollIntoView?.({ block: 'start' });
    };
    const now = find();
    if (now) { apply(now); return; }
    const watch = new MutationObserver(() => {
      const el = find();
      if (el && focusFor.current === screen) { watch.disconnect(); apply(el); }
    });
    watch.observe(main, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-screen-heading'] });
    return () => watch.disconnect();
  }, [screen, route.view]);
  useEffect(() => { void controller.start(); }, [controller]);
  // A launch link pasted into this open tab arrives as an address change, not a page load.
  useEffect(() => router.subscribe(() => controller.takeLaunch()), [router, controller]);
  const navigate = useCallback((next: Route, options?: { replace?: boolean }) => {
    dismissReportLanding();
    setPasswordSet(false);
    router.navigate(next, options);
  }, [router]);

  const signedIn = session.status === 'authenticated' ? session : null;
  // A session that must change its password sees only that screen and logout: nothing else is
  // mounted, so no other request is made with it.
  const forced = signedIn?.mustChangePassword === true;
  // The admin area exists only for admins; a stale choice falls back to projects.
  const shown: View = forced ? 'account' : view === 'admin' && !signedIn?.isAdmin ? 'projects' : (view === 'account') && !signedIn ? 'projects' : view;
  const cancelLanding = shown === 'projects' && signedIn && pendingReport.current ? dismissReportLanding : undefined;
  // The project screen names its project and run in the title itself.
  useEffect(() => {
    if (shown === 'projects' && signedIn) return;
    document.title = !signedIn && shown !== 'doctor' && shown !== 'tools' ? t.pageTitle(t.session.anonymous.title)
      : shown === 'doctor' || shown === 'tools' ? t.pageTitle(t.nav.doctor)
      : shown === 'admin' ? t.pageTitle(t.accounts.nav.admin)
      : shown === 'account' ? t.pageTitle(t.accounts.password.title)
      : t.appName;
  }, [shown, signedIn]);
  const projectRoute = route.view === 'project' ? { projectId: route.projectId, tab: route.tab, runId: null, baseline: null }
    : route.view === 'run' ? { projectId: route.projectId, tab: 'run' as const, runId: route.runId, baseline: route.baseline, finding: route.finding ?? null, comparison: route.comparison === true }
    : { projectId: null, tab: 'run' as const, runId: null, baseline: null };

  return <>
    <a className="skip" href="#main" onClick={e => { e.preventDefault(); dismissReportLanding(); document.getElementById('main')?.focus(); }}>{t.skipToMain}</a>
    <main onClickCapture={cancelLanding} onKeyDownCapture={cancelLanding} onWheelCapture={cancelLanding} onTouchMoveCapture={cancelLanding}>
      <header>
        <span className="brand"><Mark className="brand-mark" /><span className="brand-name">{t.appName}<span>{t.eyebrow}</span></span></span>
        {!forced && <nav aria-label={t.nav.label}>
          <NavButton current={shown} view="projects" onSelect={() => navigate({ view: 'projects' })}>{t.nav.projects}</NavButton>
          <NavButton current={shown === 'doctor' ? 'tools' : shown} view="tools" onSelect={() => navigate({ view: 'tools' })}>{t.nav.doctor}</NavButton>
          {signedIn?.isAdmin && <NavButton current={shown} view="admin" onSelect={() => navigate({ view: 'admin', tab: 'users' })}>{t.accounts.nav.admin}</NavButton>}
        </nav>}
        <div className="session">
          {signedIn && <AccountMenu session={signedIn} forced={forced} current={shown} onAccount={() => navigate({ view: 'account' })} onLogout={() => void controller.logout()} />}
        </div>
      </header>
      {signedIn?.logoutFailed && <p role="alert" className="error">{t.session.logoutFailed}</p>}
      {passwordSet && !forced && shown === 'projects' && <p role="status">{t.accounts.password.done}</p>}
      {signedIn?.isAdmin && linkOnly(signedIn) && shown !== 'account' && <p className="notice" id="login-email-prompt">{t.accounts.password.emailPrompt}{' '}
        <button type="button" onClick={() => navigate({ view: 'account' })}>{t.accounts.password.emailPromptAction}</button></p>}
      <div id="main" tabIndex={-1}><ErrorBoundary resetKey={`${shown}:${screen}`}>
        {/* A hidden previous screen still has headings. Unmount it before finding the new focus target. */}
        <Suspense key={shown} fallback={<Skeleton label={t.projects.loading} shape="block" />}>
          {shown === 'doctor' ? <DoctorView />
            : shown === 'tools' && session.status === 'checking' ? <ConnectionPanel session={session} controller={controller} />
            : shown === 'tools' ? (signedIn && !forced ? <ToolsView api={api} onRuntimePaths={signedIn.isAdmin ? () => navigate({ view: 'admin', tab: 'runtimes' }) : undefined} onOpenCode={signedIn.isAdmin ? () => navigate({ view: 'admin', tab: 'opencode' }) : undefined} /> : <DoctorView />)
            : !signedIn ? <ConnectionPanel session={session} controller={controller} />
            : shown === 'account' ? <>
              <PasswordForm key={signedIn.userId} controller={controller} user={signedIn} forced={forced} onDone={() => { if (forced) { router.navigate({ view: 'projects' }, { replace: true }); setPasswordSet(true); } }} />
              {!forced && <GitTokens api={api} />}
              {!forced && <p><button type="button" onClick={() => navigate({ view: 'projects' })}>{t.accounts.password.back}</button></p>}
            </>
            : shown === 'admin' ? <AdminView api={api} controller={controller} me={signedIn.userId} initialTab={route.view === 'admin' ? route.tab : 'users'} onTab={tab => navigate({ view: 'admin', tab })} />
            : <ProjectsView api={api} userId={signedIn.userId} isAdmin={signedIn.isAdmin} idempotency={idempotency} route={projectRoute} router={router} navigate={navigate} claimReportLanding={claimReportLanding} />}
        </Suspense>
      </ErrorBoundary></div>
    </main>
  </>;
}

// A login-link-only account has neither a username nor an email (the first administrator `codeye up` creates).
const linkOnly = (s: { username: string | null; email?: string }) => s.username === null && !s.email;

// Menu entries change the address (router.ts); the address bar is what a user shares.
function NavButton({ current, view, onSelect, children }: { current: View; view: View; onSelect: () => void; children: string }) {
  return <button type="button" aria-current={current === view ? 'page' : undefined} onClick={onSelect}
    onFocus={event => {
      // At high zoom the browser may expose only part of a focused label.
      // Keep pointer targets stationary between pointerdown and click.
      const button = event.currentTarget;
      const nav = button.parentElement;
      if (button.matches(':focus-visible') && nav && nav.scrollWidth > nav.clientWidth) {
        button.scrollIntoView({ block: 'nearest', inline: 'center' });
      }
    }}>{children}</button>;
}

// The account menu: a button that opens a small panel with the password change, the theme choice
// and sign-out. It is a disclosure, not a modal: Escape closes it and returns focus to the button,
// and focus or a click leaving it closes it without being pulled back. A session that must change
// its password has nothing else to offer, so it shows sign-out directly.
function AccountMenu({ session, forced, current, onAccount, onLogout }: { session: Authenticated; forced: boolean; current: View; onAccount: () => void; onLogout: () => void }) {
  const m = t.accounts.menu;
  const name = personName({ username: session.username, email: session.email, display_name: session.displayName }) ?? m.unnamed(session.userId.slice(0, 8));
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const toggle = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener('pointerdown', away);
    return () => document.removeEventListener('pointerdown', away);
  }, [open]);
  const logout = <button type="button" onClick={onLogout} disabled={session.loggingOut} aria-busy={session.loggingOut}>{session.loggingOut ? t.session.loggingOut : t.session.logout}</button>;
  if (forced) return <div className="account" role="group" aria-label={m.label}><span className="small">{name}</span>{logout}</div>;
  return <div className="account" role="group" aria-label={m.label} ref={box}
    onKeyDown={e => { if (e.key === 'Escape' && open) { e.stopPropagation(); setOpen(false); toggle.current?.focus(); } }}
    onBlur={e => { if (open && e.relatedTarget instanceof Node && !e.currentTarget.contains(e.relatedTarget)) setOpen(false); }}>
    <button type="button" ref={toggle} className="account-toggle" aria-expanded={open} aria-controls={panelId} aria-label={m.toggle(name)}
      aria-current={current === 'account' ? 'page' : undefined} onClick={() => setOpen(o => !o)}>
      <span className="avatar" aria-hidden="true">{[...name][0]?.toUpperCase() ?? '?'}</span>
      <span className="account-name">{name}</span>
      {session.isAdmin && <span className="badge role-badge">{m.admin}</span>}
      <span className="chevron" aria-hidden="true" />
    </button>
    <div id={panelId} className="account-panel" hidden={!open}>
      <p className="account-who"><strong>{session.displayName ?? session.username ?? session.email ?? m.unnamed(session.userId.slice(0, 8))}</strong>
        {(session.username ?? session.email) && session.displayName ? <> <span className="small">{session.username ?? session.email}</span></> : null}
        {session.isAdmin && <> <span className="badge role-badge">{m.admin}</span></>}</p>
      <button type="button" className="menu-item" onClick={() => { setOpen(false); onAccount(); }}>{linkOnly(session) ? m.accountEmail : m.account}</button>
      <ThemeChoiceField />
      <div className="menu-foot">{logout}</div>
    </div>
  </div>;
}

function ConnectionPanel({ session, controller }: { session: SessionState; controller: SessionController }) {
  if (session.status === 'checking') return <section className="panel state-card" role="status"><p>{t.session.checking}</p></section>;
  if (session.status === 'unavailable') {
    return <section className="panel state-card" aria-labelledby="conn-title">
      <h1 id="conn-title">{t.session.unavailable.title}</h1>
      <p role="alert">{t.session.unavailable.body}</p>
      <p><CopyText text={t.session.unavailable.command} /></p>
      <p className="small">{t.session.unavailable.hint}</p>
      <button type="button" onClick={() => void controller.retry()}>{t.session.unavailable.retry}</button>
    </section>;
  }
  if (session.status === 'anonymous') {
    return <section className="panel signin" aria-labelledby="login-title">
      <h1 id="login-title">{t.session.anonymous.title}</h1>
      <p role={session.reason === 'launch_rejected' || session.reason === 'expired' ? 'alert' : undefined}>{t.session.anonymous[session.reason]}</p>
      <p><CopyText text={t.session.anonymous.command} label={t.session.anonymous.commandLabel} /></p>
      <SignInForm controller={controller} />
    </section>;
  }
  return null;
}
