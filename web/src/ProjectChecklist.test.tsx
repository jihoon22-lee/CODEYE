// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import example from '../../examples/project-checklist.json';
import { createApi, type Project } from './api';
import { afterSave, changed, draftOf, editOf, parseChecklist } from './checklist';
import { formatInstant } from './format';
import { analysisKo } from './locales/analysis-ko';
import { checklistKo as c } from './locales/checklist-ko';
import { ko } from './locales/ko';
import { ProjectChecklist } from './ProjectChecklist';
import { formatRoute, parseRoute } from './router';
import { PROJECT, apiError, inView, json, mockFetch, type Call, type Handler } from './test-utils';

// TC-1738: the checklist of a project on its screen: what every analysis checks, how each item came
// out last, how the parts are run, and a person's changes saved all at once.

afterEach(cleanup);

const URL = '/api/v1/projects/p1/checklist';
const saved = example.checklist;
const k = analysisKo.implementation;

function open(answer: Handler = () => json(200, saved), project: Partial<Project> = {}) {
  const m = mockFetch(answer);
  const onForbidden = vi.fn();
  render(<ProjectChecklist api={createApi({ fetch: m.fetch })} project={{ ...PROJECT, ...project } as Project} runHref={r => `#/r/${r}`} onForbidden={onForbidden} />);
  return { calls: m.calls, puts: () => m.calls.filter((x: Call) => x.method === 'PUT'), onForbidden };
}
const item = (name: string) => screen.findByRole('listitem', { name });
const button = (within_: HTMLElement, name: string) => within(within_).getByRole('button', { name });
const type = (label: string, value: string, where: HTMLElement = document.body) => fireEvent.change(within(where).getByLabelText(label), { target: { value } });
const save = () => fireEvent.click(screen.getByRole('button', { name: c.save }));

describe('the project checklist', () => {
  it('shows the items by kind with who wrote them, where they are and how they came out last', async () => {
    const { calls } = open();
    const signIn = await item('로그인');
    expect(calls[0]!.url).toBe(URL);
    expect(within(signIn).getByText(saved.items[0]!.how_to_check)).toBeTruthy();
    expect(within(signIn).getByText('src/auth/login.ts:42-88')).toBeTruthy();
    expect(within(signIn).getByText(c.edited)).toBeTruthy();
    expect(within(signIn).getByText(k.level.broken!)).toBeTruthy();
    expect(within(signIn).getByText(c.problems(2), { exact: false })).toBeTruthy();
    expect(within(await item('주문 목록 화면')).getByText(`${k.testResult.no_test} · `, { exact: false })).toBeTruthy();
    expect(within(await item('주문 목록 화면')).queryByText(`${c.results.test} ${k.testResult.no_test}`, { exact: false })).toBeNull();
    const added = await item('밤마다 내보내기');
    expect(within(added).getByText(c.added)).toBeTruthy();
    expect(inView(within(added).getByText(c.missing('이 이름의 명령이 코드에 없다')))).toBe(true);
    expect(within(added).queryByText(k.level.works!)).toBeNull();
    expect(screen.getAllByRole('heading', { level: 3 }).map(h => h.textContent)).toEqual([
      ...['feature', 'screen', 'command'].map(kind => c.group(k.kinds[kind]!, 1)), c.recipes]);
    expect(screen.getByText(c.savedBy(formatInstant(saved.created_at), 'dana'), { exact: false })).toBeTruthy();
    expect(screen.getByRole('link', { name: c.lastAnalysis }).getAttribute('href')).toBe(`#/r/${saved.last_analysis.run_id}`);
    expect(screen.queryByText('팩스 알림')).toBeNull();
    fireEvent.click(screen.getByText(c.removed(saved.removed.length)));
    expect(within(await item('팩스 알림')).getByText(c.removedBecause('더 쓰지 않는 기능'))).toBeTruthy();
  });

  it('retains the restored item and its edits when removed rows are unmounted', async () => {
    open();
    const toggle = await screen.findByText(c.removed(saved.removed.length));
    fireEvent.click(toggle);
    const fax = await item('팩스 알림');
    fireEvent.click(button(fax, c.restore('팩스 알림')));
    fireEvent.click(button(fax, c.edit('팩스 알림')));
    type(c.name, '새 알림', fax);
    fireEvent.click(toggle);
    await waitFor(() => expect(fax.isConnected).toBe(false));
    expect(screen.getByText(c.unsaved)).toBeTruthy();
    fireEvent.click(toggle);
    expect(within(await item('팩스 알림')).getByDisplayValue('새 알림')).toBeTruthy();
  });

  it('detects precisely the edits the normalized request would send', () => {
    const c = parseChecklist(saved);
    const d = draftOf(c);
    const original = JSON.stringify(editOf(c.revision, d));
    function check() {
      expect(changed(c, d)).toBe(JSON.stringify(editOf(c.revision, d)) !== original);
    }
    check();
    const r = d.recipes[0]!;
    r.text.settings = '  DATABASE_URL  \n \n PORT\n';
    check();
    expect(changed(c, d)).toBe(false);
    r.text.test += ' ';
    check();
    r.text.test = r.saved.test;
    const removed = d.items.at(-1)!;
    removed.name += '!';
    check();
    removed.reason += '!';
    check();
    removed.reason = removed.reason.slice(0, -1);
    removed.out = false;
    check();
    removed.out = true;
    d.items[0]!.out = true;
    check();
    d.items[0]!.out = false;
    d.items.reverse();
    check();
    d.items.reverse();
    d.items.push({ ...d.items[0]!, saved: null, key: 'new', out: true });
    check();
    d.items.at(-1)!.out = false;
    check();
    d.items.pop();
    d.recipes.pop();
    check();
  });

  it('shows how a part is run and why an analysis changed it', async () => {
    open();
    const web = await screen.findByRole('group', { name: 'web' });
    expect(within(web).getByText('npm run build')).toBeTruthy();
    expect(within(web).getByText('DATABASE_URL, PORT')).toBeTruthy();
    expect(within(web).getByText('npm install --offline')).toBeTruthy();
    expect(within(web).getByText('받아 둔 패키지가 없다', { exact: false })).toBeTruthy();
  });

  it('gives a member who may not change the settings the list alone', async () => {
    open(undefined, { role: 'viewer', can_manage: false });
    await item('로그인');
    expect(screen.queryAllByRole('button')).toEqual([]);
    expect(screen.getByText(ko.improve.needsManager)).toBeTruthy();
  });

  it('saves every change at once with the revision that was read', async () => {
    const after = { ...saved, revision: 5, author: { ...saved.author, name: 'minji' } };
    const { puts } = open(call => (call.method === 'PUT' ? json(200, after) : json(200, saved)));
    const signIn = await item('로그인');
    expect(screen.queryByRole('button', { name: c.save })).toBeNull();
    fireEvent.click(button(signIn, c.edit('로그인')));
    type(c.name, '비밀번호로 들어가기', signIn);
    type(c.how, '세 번 틀린 뒤에도 들어가지는지 본다', signIn);

    fireEvent.click(button(await item('밤마다 내보내기'), c.remove('밤마다 내보내기')));
    type(c.reason, '다른 저장소로 옮겼다', await item('밤마다 내보내기'));
    fireEvent.click(screen.getByText(c.removed(saved.removed.length)));
    fireEvent.click(button(await item('팩스 알림'), c.restore('팩스 알림')));

    fireEvent.click(screen.getByRole('button', { name: c.add }));
    const form = screen.getByRole('form', { name: c.add });
    type(c.kind, 'api', form);
    type(c.name, 'GET /health', form);
    type(c.how, '200을 답하는지 본다', form);
    fireEvent.click(button(form, c.addNow));

    const web = screen.getByRole('group', { name: 'web' });
    fireEvent.click(button(web, c.edit('web')));
    type(c.fields.install, 'npm ci --no-audit', web);
    type(c.fields.settings, 'DATABASE_URL\nPORT\nLOG_LEVEL', web);
    expect(puts()).toEqual([]);
    expect(screen.getByText(c.unsaved)).toBeTruthy();
    save();
    await screen.findByText(c.saved);
    expect(puts().map(x => [x.url, x.body])).toEqual([[URL, {
      revision: 4,
      items: [
        { id: 'sign-in', kind: 'feature', name: '비밀번호로 들어가기', how_to_check: '세 번 틀린 뒤에도 들어가지는지 본다' },
        { id: 'orders-list', kind: 'screen', name: '주문 목록 화면', how_to_check: '목록을 열고 다음 쪽으로 넘긴다' },
        { id: 'fax-notice', kind: 'feature', name: '팩스 알림', how_to_check: '주문을 넣고 알림을 본다' },
        { kind: 'api', name: 'GET /health', how_to_check: '200을 답하는지 본다' },
      ],
      removed: [{ id: 'nightly-export', reason: '다른 저장소로 옮겼다' }],
      recipes: [{
        component_id: 'web', install: 'npm ci --no-audit', build: 'npm run build', test: 'npm test', start: 'DATABASE_URL=$DATABASE_URL npm start',
        ready_check: 'http://127.0.0.1:3000/health가 200', stop: '', settings: ['DATABASE_URL', 'PORT', 'LOG_LEVEL'], services: ['postgresql'],
      }],
    }]]);
    // The screen is what the server stored, and there is nothing left to save.
    expect(await item('로그인')).toBeTruthy();
    expect(screen.getByText('minji', { exact: false })).toBeTruthy();
    expect(screen.queryByRole('button', { name: c.save })).toBeNull();
  });

  it('keeps edits made during a save and uses the acknowledged revision next', async () => {
    let reply!: (response: Response) => void;
    const waiting = new Promise<Response>(resolve => { reply = resolve; });
    const { puts } = open(call => call.method === 'PUT' ? waiting : json(200, saved));
    const signIn = await item('로그인');
    fireEvent.click(button(signIn, c.edit('로그인')));
    type(c.name, '먼저 보낸 이름', signIn);
    save();
    type(c.name, '마지막 이름', signIn);
    const web = await screen.findByRole('group', { name: 'web' });
    fireEvent.click(button(web, c.edit('web')));
    type(c.fields.start, 'npm run local', web);
    reply(json(200, { ...saved, revision: 5, items: saved.items.map((x, i) => i ? x : { ...x, name: '먼저 보낸 이름' }) }));
    await screen.findByRole('button', { name: c.save });
    expect(screen.getByDisplayValue('마지막 이름')).toBeTruthy();
    expect(screen.queryByText(c.saved)).toBeNull();
    save();
    await waitFor(() => expect(puts()).toHaveLength(2));
    expect(puts()[1]!.body).toMatchObject({ revision: 5,
      items: expect.arrayContaining([expect.objectContaining({ name: '마지막 이름' })]),
      recipes: [expect.objectContaining({ start: 'npm run local' })] });
  });

  it('pairs server-assigned IDs to additions even when a row disappeared during a save', () => {
    const fresh = (key: string) => ({ key, saved: null, kind: 'feature', name: key, how: '확인', out: false, reason: '' });
    const sent = { items: [fresh('new 1'), fresh('new 2')], recipes: [] };
    const current = { items: [{ ...fresh('new 2'), name: '고친 이름' }, fresh('new 3')], recipes: [] };
    const stored = parseChecklist({ ...saved, revision: 5, removed: [], recipes: [],
      items: sent.items.map((x, i) => ({ ...saved.items[0], id: 'added-' + i, name: x.name, how_to_check: x.how })) });
    const edit = editOf(stored.revision, afterSave(stored, sent, current));
    expect(edit.removed).toEqual([{ id: 'added-0', reason: '' }]);
    expect(edit.items).toEqual([
      { id: 'added-1', kind: 'feature', name: '고친 이름', how_to_check: '확인' },
      { kind: 'feature', name: 'new 3', how_to_check: '확인' },
    ]);
  });

  it('goes back to what was read, and a change undone by hand is no change', async () => {
    const { puts } = open();
    fireEvent.click(button(await item('로그인'), c.remove('로그인')));
    fireEvent.click(button(await item('로그인'), c.restore('로그인')));
    expect(screen.queryByText(c.unsaved)).toBeNull();
    fireEvent.click(button(await item('로그인'), c.edit('로그인')));
    type(c.name, '', await item('로그인'));
    fireEvent.click(screen.getByRole('button', { name: c.discard }));
    expect(await item('로그인')).toBeTruthy();
    expect(screen.queryByText(c.unsaved)).toBeNull();
    expect(puts()).toEqual([]);
  });

  it('names the parts the server refused and keeps what was written', async () => {
    open(call => (call.method === 'PUT' ? new Response(JSON.stringify(example.refused), { status: 422 }) : json(200, saved)));
    const web = await screen.findByRole('group', { name: 'web' });
    fireEvent.click(button(web, c.edit('web')));
    type(c.fields.start, 'TOKEN=abc npm start', web);
    save();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(c.refused);
    expect(within(alert).getByText(c.fault('web', c.fields.start, c.faults.secret_value!))).toBeTruthy();
    expect(within(alert).getByText(c.fault('밤마다 내보내기', null, c.faults.left_out!))).toBeTruthy();
    const start = within(web).getByLabelText(c.fields.start) as HTMLTextAreaElement;
    expect([start.value, start.getAttribute('aria-invalid')]).toEqual(['TOKEN=abc npm start', 'true']);
    expect(screen.getByRole('button', { name: c.save })).toBeTruthy();
  });

  it('says when a newer list was saved meanwhile and reads it on request', async () => {
    let revision = 4;
    open(call => (call.method === 'PUT' ? (revision = 5, apiError(409, 'CONFLICT')) : json(200, { ...saved, revision, items: saved.items.slice(0, revision === 4 ? 3 : 2) })));
    fireEvent.click(button(await item('로그인'), c.remove('로그인')));
    save();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(c.conflict);
    expect(screen.getByText(c.unsaved)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: c.readNewest }));
    await waitFor(() => expect(screen.queryByRole('listitem', { name: '밤마다 내보내기' })).toBeNull());
    expect(within(await item('로그인')).getByRole('button', { name: c.remove('로그인') })).toBeTruthy();
  });

  it('keeps subsequent edits during a conflict reload until the user asks again', async () => {
    let reply!: (response: Response) => void;
    const waiting = new Promise<Response>(resolve => { reply = resolve; });
    const newer = { ...saved, revision: 5, items: saved.items.map((x, i) => i ? x : { ...x, name: '새 이름' }) };
    let reads = 0;
    const { puts } = open(call => {
      if (call.method === 'PUT') return apiError(409, 'CONFLICT');
      if (++reads === 1) return json(200, saved);
      return reads === 2 ? waiting : json(200, newer);
    });
    const signIn = await item('로그인');
    fireEvent.click(button(signIn, c.edit('로그인')));
    type(c.name, '처음 변경', signIn);
    save();
    fireEvent.click(await screen.findByRole('button', { name: c.readNewest }));
    expect(screen.getByRole('button', { name: c.loading }).hasAttribute('disabled')).toBe(true);
    type(c.name, '새로 적은 이름', signIn);
    const web = await screen.findByRole('group', { name: 'web' });
    fireEvent.click(button(web, c.edit('web')));
    type(c.fields.start, 'npm run local', web);
    save();
    expect(puts()).toHaveLength(1);
    expect(screen.getByRole('button', { name: c.discard }).hasAttribute('disabled')).toBe(true);
    reply(json(200, newer));

    await screen.findByText(c.keptDuringReload);
    expect(screen.getByDisplayValue('새로 적은 이름')).toBeTruthy();
    expect(screen.getByDisplayValue('npm run local')).toBeTruthy();
    expect(screen.getByText(c.unsaved)).toBeTruthy();
    expect(screen.queryByText(c.saved)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: c.readNewest }));
    await item('새 이름');
    expect(screen.queryByText(c.unsaved)).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(reads).toBe(3);
  });

  it('retains the draft after a failed conflict reload and permits another read', async () => {
    let reads = 0;
    open(call => {
      if (call.method === 'PUT') return apiError(409, 'CONFLICT');
      if (++reads === 1) return json(200, saved);
      if (reads === 2) return 'network';
      return json(200, { ...saved, revision: 5, items: saved.items.slice(1) });
    });
    const row = await item('로그인');
    fireEvent.click(button(row, c.edit('로그인')));
    type(c.name, '보존한 이름', row);
    save();
    fireEvent.click(await screen.findByRole('button', { name: c.readNewest }));
    const retry = await screen.findByRole('button', { name: c.readNewest });
    expect(screen.getByDisplayValue('보존한 이름')).toBeTruthy();
    expect(screen.getByText(c.unsaved)).toBeTruthy();
    fireEvent.click(retry);
    await waitFor(() => expect(screen.queryByDisplayValue('보존한 이름')).toBeNull());
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('starts a list before the first analysis', async () => {
    const empty = { revision: 0, created_at: null, author: null, items: [], removed: [], recipes: [], last_analysis: null };
    const { puts } = open(call => (call.method === 'PUT' ? json(200, saved) : json(200, empty)));
    expect(await screen.findByText(c.empty)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: c.add }));
    type(c.name, '로그인');
    type(c.how, '들어가 본다');
    fireEvent.click(screen.getByRole('button', { name: c.addNow }));
    save();
    await screen.findByText(c.saved);
    expect(puts()[0]!.body).toEqual({ revision: 0, items: [{ kind: 'feature', name: '로그인', how_to_check: '들어가 본다' }], removed: [], recipes: [] });
  });

  it('follows the role when saving is refused, and offers another read when reading fails', async () => {
    const refused = open(call => (call.method === 'PUT' ? apiError(403, 'FORBIDDEN') : json(200, saved)));
    fireEvent.click(button(await item('로그인'), c.remove('로그인')));
    save();
    await waitFor(() => expect(refused.onForbidden).toHaveBeenCalled());
    cleanup();
    let down = true;
    open(() => (down ? (down = false, apiError(503, 'UNAVAILABLE', 'm', true)) : json(200, saved)));
    fireEvent.click(await screen.findByRole('button', { name: c.reload }));
    expect(await item('로그인')).toBeTruthy();
  });

  it('has its own address among the tabs of a project', () => {
    expect(parseRoute('#/projects/p1/checklist')).toEqual({ view: 'project', projectId: 'p1', tab: 'checklist' });
    expect(formatRoute({ view: 'project', projectId: 'p1', tab: 'checklist' })).toBe('#/projects/p1/checklist');
  });
});
