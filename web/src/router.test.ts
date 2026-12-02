// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createRouter, formatRoute, parseRoute, screenKey, type Route } from './router';

const P = '11111111-2222-4333-8444-555555555555';
const R = '66666666-7777-4888-8999-aaaaaaaaaaaa';
const B = '99999999-7777-4888-8999-aaaaaaaaaaaa';

const at = (hash: string) => window.history.replaceState(null, '', '/' + hash);
// jsdom moves through history asynchronously and then fires popstate.
const popped = () => new Promise<void>(resolve => window.addEventListener('popstate', () => resolve(), { once: true }));

afterEach(() => at(''));

describe('route addresses', () => {
  it('reads and writes every screen', () => {
    const routes: Route[] = [
      { view: 'projects' },
      { view: 'project', projectId: P, tab: 'run' },
      { view: 'project', projectId: P, tab: 'runs' },
      { view: 'project', projectId: P, tab: 'members' },
      { view: 'project', projectId: P, tab: 'audit' },
      { view: 'project', projectId: P, tab: 'manage' },
      { view: 'run', projectId: P, runId: R, baseline: null },
      { view: 'run', projectId: P, runId: R, baseline: B },
      { view: 'run', projectId: P, runId: R, baseline: null, finding: 'fnd_8dc98efebf4ba6bda61d' },
      { view: 'run', projectId: P, runId: R, baseline: B, finding: 'review_s002_investigate_1' },
      { view: 'tools' }, { view: 'doctor' }, { view: 'account' },
      { view: 'admin', tab: 'users' }, { view: 'admin', tab: 'service' }, { view: 'admin', tab: 'runtimes' },
      { view: 'admin', tab: 'opencode' }, { view: 'admin', tab: 'providers' }, { view: 'admin', tab: 'audit' },
    ];
    for (const route of routes) expect(parseRoute(formatRoute(route))).toEqual(route);
    expect(formatRoute({ view: 'run', projectId: P, runId: R, baseline: B })).toBe(`#/projects/${P}/runs/${R}/compare/${B}`);
  });

  it('reads the older codeye up link and falls back to the project list for anything else', () => {
    expect(parseRoute(`#project=${P}&run=${R}`)).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    expect(parseRoute(`#launch=tok&project=${P}&run=${R}`)).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    expect(parseRoute(`#project=${P}`)).toEqual({ view: 'project', projectId: P, tab: 'run' });
    for (const hash of ['', '#', '#/', '#/nowhere', '#project=../x', '#/projects/a%2Fb', '#/projects/<script>', '#main']) expect(parseRoute(hash)).toEqual({ view: 'projects' });
    expect(parseRoute(`#/projects/${P}/unknown`)).toEqual({ view: 'project', projectId: P, tab: 'run' });
    expect(parseRoute('#/admin/nope')).toEqual({ view: 'admin', tab: 'users' });
  });

  it('opens a run at one finding and drops a finding segment it cannot read', () => {
    expect(formatRoute({ view: 'run', projectId: P, runId: R, baseline: null, finding: 'fnd_1' })).toBe(`#/projects/${P}/runs/${R}/findings/fnd_1`);
    expect(formatRoute({ view: 'run', projectId: P, runId: R, baseline: B, finding: 'fnd_1' })).toBe(`#/projects/${P}/runs/${R}/compare/${B}/findings/fnd_1`);
    expect(parseRoute(`#/projects/${P}/runs/${R}/findings/a%20b`)).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    expect(parseRoute(`#/projects/${P}/runs/${R}/findings`)).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    expect(parseRoute(`#/projects/${P}/runs/${R}/compare/x%2Fy/findings/fnd_1`)).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    // Changing the finding keeps the run screen, so the focus stays where the reader is.
    expect(screenKey({ view: 'run', projectId: P, runId: R, baseline: null, finding: 'fnd_1' })).toBe(screenKey({ view: 'run', projectId: P, runId: R, baseline: null }));
  });

  it('keeps a finding link through a reload', () => {
    at(`#/projects/${P}/runs/${R}/findings/fnd_1`);
    expect(createRouter(window).getRoute()).toEqual({ view: 'run', projectId: P, runId: R, baseline: null, finding: 'fnd_1' });
    expect(window.location.hash).toBe(`#/projects/${P}/runs/${R}/findings/fnd_1`);
  });

  it('keys screens without their tabs, so a tab change keeps the focus where the user is', () => {
    expect(screenKey({ view: 'project', projectId: P, tab: 'runs' })).toBe(screenKey({ view: 'project', projectId: P, tab: 'members' }));
    expect(screenKey({ view: 'run', projectId: P, runId: R, baseline: null })).toBe(screenKey({ view: 'run', projectId: P, runId: R, baseline: B }));
    expect(screenKey({ view: 'run', projectId: P, runId: R, baseline: null })).not.toBe(screenKey({ view: 'project', projectId: P, tab: 'run' }));
  });
});

describe('the router', () => {
  it('pushes entries that Back and Forward return to, telling subscribers each time', async () => {
    at('#/projects');
    const router = createRouter(window);
    const seen: string[] = [];
    const stop = router.subscribe(() => seen.push(formatRoute(router.getRoute())));
    router.navigate({ view: 'project', projectId: P, tab: 'run' });
    router.navigate({ view: 'project', projectId: P, tab: 'runs' });
    router.navigate({ view: 'project', projectId: P, tab: 'runs' }); // the same address: no new entry
    expect(window.location.hash).toBe(`#/projects/${P}/runs`);
    let back = popped();
    window.history.back();
    await back;
    expect(router.getRoute()).toEqual({ view: 'project', projectId: P, tab: 'run' });
    back = popped();
    window.history.back();
    await back;
    expect(router.getRoute()).toEqual({ view: 'projects' });
    const forward = popped();
    window.history.forward();
    await forward;
    expect(router.getRoute()).toEqual({ view: 'project', projectId: P, tab: 'run' });
    expect(seen).toEqual([`#/projects/${P}`, `#/projects/${P}/runs`, `#/projects/${P}`, '#/projects', `#/projects/${P}`]);
    stop();
  });

  it('restores the same screen after a reload (a new router on the same address)', () => {
    at('#/projects');
    createRouter(window).navigate({ view: 'run', projectId: P, runId: R, baseline: B });
    const reloaded = createRouter(window);
    expect(reloaded.getRoute()).toEqual({ view: 'run', projectId: P, runId: R, baseline: B });
  });

  it('replaces an older link with the canonical route in place, but leaves a launch token to the session', () => {
    at(`#project=${P}&run=${R}`);
    const length = window.history.length;
    const router = createRouter(window);
    expect(window.location.hash).toBe(`#/projects/${P}/runs/${R}`);
    expect(window.history.length).toBe(length);
    expect(router.getRoute()).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    at(`#launch=SECRET&project=${P}&run=${R}`);
    const replace = vi.spyOn(window.history, 'replaceState');
    const withToken = createRouter(window);
    expect(replace).not.toHaveBeenCalled();
    expect(withToken.getRoute()).toEqual({ view: 'run', projectId: P, runId: R, baseline: null });
    replace.mockRestore();
  });

  it('follows an address changed outside it (a link, an edited address bar)', () => {
    at('#/projects');
    const router = createRouter(window);
    const listener = vi.fn();
    const stop = router.subscribe(listener);
    at('#/tools');
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(listener).toHaveBeenCalledTimes(1);
    expect(router.getRoute()).toEqual({ view: 'tools' });
    // The same screen spelled differently is the same route object (no re-render).
    const before = router.getRoute();
    at('#/tools/');
    expect(router.getRoute()).toBe(before);
    stop();
  });
});
