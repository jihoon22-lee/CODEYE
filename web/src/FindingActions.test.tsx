// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import sectioned from '../../examples/report.json';
import example from '../../examples/comparison.json';
import { createApi } from './api';
import { parseAnalysisReport } from './analysisReport';
import { parseComparison, type Comparison } from './comparison';
import { ReportDocument, ReportPanel } from './ReportPanel';
import type { ComparisonLoad } from './HistoryView';
import { apiError, json, mockFetch } from './test-utils';

const RUN = example.run_id;
const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v)) as T;
const title = (i: number) => `go vet 진단 ${i + 1}`;
const reviewed = example.findings.find(f => f.review_match === 'applied')!;
const open = example.findings.find(f => f.review_match === 'none')!;
const index = (id: string) => example.findings.findIndex(f => f.finding_id === id);

// A flat published report whose findings are the comparison example's findings.
function reportDoc() {
  const findings = example.findings.map((s, i) => ({
    id: s.finding_id, fingerprint: s.fingerprint, title: title(i), category: 'correctness', severity: 'medium', validation: 'unreviewed',
    disposition: s.publication_disposition, severity_reason: '도구 진단', impact: '검토 필요', conditions: [{ statement: '도구 진단' }],
    recommendation: { summary: '확인' }, verification: ['go vet 재실행'], limitations: [], counterevidence_ids: [],
    claims: [{ assertion: '진단', kind: 'observed', evidence_ids: ['ev1'] }],
    evidence: [{ id: 'ev1', kind: 'tool', description: 'go vet', location: { path: 'bad/bad.go', start_line: 14, end_line: 14 } }],
    locations: [{ snapshot_id: 'snap2', path: 'bad/bad.go', start_line: 14, end_line: 14 }],
  }));
  return {
    schema_version: '0.1', demo: false, run_id: RUN, revision: example.revision, status: 'completed', quality_verdict: 'issues_found',
    inputs: { snapshot_id: 'snap2' },
    summary: { total_findings: findings.length, actionable_findings: 0, pending_candidates: findings.length, refuted_findings: 0, raw_observations: 0 },
    coverage: { ai_review: { status: 'not_requested' } }, observations: [], tasks: [], limitations: [], findings,
  };
}
const report = () => parseAnalysisReport(reportDoc(), RUN);
const href = (id: string) => 'https://codeye.example/#/projects/p/runs/' + RUN + '/findings/' + id;

function show(load: ComparisonLoad, fetchImpl?: typeof fetch, focus: string | null = null) {
  const api = createApi({ fetch: fetchImpl ?? mockFetch(() => json(500, {})).fetch });
  const reload = vi.fn();
  render(<ReportDocument report={report()} history={{ load, api, reload }} links={{ focus, href }} />);
  return reload;
}
const ready = (c: Comparison): ComparisonLoad => ({ state: 'ready', value: c });
const card = (i: number) => {
  const el = screen.getByText(title(i)).closest('details')!;
  if (!el.open) fireEvent.click(el.querySelector('summary')!);
  return el;
};
const actions = (el: HTMLElement) => within(el).getByRole('group', { name: /^발견 처리:/ });

let writes: string[];
beforeEach(() => {
  writes = [];
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (text: string) => { writes.push(text); } } });
});
afterEach(() => {
  cleanup();
  Reflect.deleteProperty(navigator, 'clipboard');
});

describe('the judgement on a finding card', () => {
  it("shows this revision's judgement next to the project's current one, and says when they differ", () => {
    const doc = clone(example);
    // Reopened after publication: this revision keeps its false positive.
    const f = doc.findings.find(x => x.finding_id === reviewed.finding_id)!;
    f.current_disposition = 'open';
    f.review_match = 'reverted';
    doc.summary.current.hidden_findings = 0;
    show(ready(parseComparison(doc, RUN)));
    const el = actions(card(index(reviewed.finding_id)));
    expect(within(el).getByText(`이 보고서(리비전 ${example.revision}) 게시 시점`).nextElementSibling!.textContent).toBe('오탐');
    expect(within(el).getByText('현재 프로젝트 판정').nextElementSibling!.textContent).toBe('열림');
    expect(within(el).getByRole('note').textContent).toMatch(/집계는 게시 시점 판정으로 계산한 값 그대로입니다/);
    // The card's summary names both judgements too.
    expect(screen.getByText(/게시 시점 오탐 → 현재 열림/)).toBeTruthy();
  });

  it('keeps the revision judgement and says why when the current one cannot be read', () => {
    show({ state: 'failed', error: { message: 'x', detail: null, requestId: null } });
    const el = actions(card(index(reviewed.finding_id)));
    expect(within(el).getByText('오탐')).toBeTruthy();
    expect(within(el).getByText(/현재 판정을 불러오지 못했습니다/)).toBeTruthy();
    expect(within(el).queryByRole('group', { name: '판정' })).toBeNull();
  });

  it('records a quick judgement with a fixed reason when none is written, then reveals the finding again', async () => {
    const doc = clone(example);
    doc.can_review = true;
    const m = mockFetch(() => json(201, { version: 1, disposition: 'false_positive', fingerprint: open.fingerprint }));
    const reload = show(ready(parseComparison(doc, RUN)), m.fetch);
    const el = actions(card(index(open.finding_id)));
    const group = within(el).getByRole('group', { name: '판정' });
    // An open finding offers no reopen.
    expect(within(group).getAllByRole('button').map(b => b.textContent)).toEqual(['오탐', '위험 수용', '수정함']);
    fireEvent.click(within(group).getByRole('button', { name: `오탐: ${title(index(open.finding_id))}` }));
    const form = within(el).getByRole('form', { name: '오탐 판정 기록' });
    expect(document.activeElement).toBe(within(form).getByLabelText('사유(선택)'));
    fireEvent.click(within(form).getByRole('button', { name: '판정 기록' }));
    await waitFor(() => expect(m.calls).toHaveLength(1));
    expect(m.calls[0]!.headers['if-none-match']).toBe('*');
    expect(m.calls[0]!.body).toEqual({
      fingerprint: open.fingerprint, disposition: 'false_positive', reason: "발견 카드에서 '오탐' 판정을 기록함(사유 입력 없음)",
      expires_at: null, path_prefix: null, run_id: RUN, revision: example.revision, finding_id: open.finding_id,
    });
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    expect(screen.getAllByText(/'오탐' 판정을 기록했습니다/).length).toBeGreaterThan(0);
  });

  it('sends the written reason and offers reopen on a judged finding', async () => {
    const doc = clone(example);
    doc.can_review = true;
    const m = mockFetch(() => json(201, { version: 2, disposition: 'open', fingerprint: reviewed.fingerprint }));
    show(ready(parseComparison(doc, RUN)), m.fetch);
    fireEvent.click(screen.getByRole('checkbox', { name: /숨긴 발견/ }));
    const el = actions(card(index(reviewed.finding_id)));
    const group = within(el).getByRole('group', { name: '판정' });
    expect(within(group).getAllByRole('button').map(b => b.textContent)).toEqual(['위험 수용', '수정함', '다시 열기']);
    fireEvent.click(within(group).getByRole('button', { name: /^다시 열기:/ }));
    const form = within(el).getByRole('form', { name: '다시 열기 판정 기록' });
    fireEvent.change(within(form).getByLabelText('사유(선택)'), { target: { value: '  다시 확인 필요 ' } });
    fireEvent.click(within(form).getByRole('button', { name: '판정 기록' }));
    await waitFor(() => expect(m.calls).toHaveLength(1));
    expect(m.calls[0]!.headers['if-match']).toBe(`"${reviewed.review!.version}"`);
    expect(m.calls[0]!.body).toMatchObject({ disposition: 'open', reason: '다시 확인 필요' });
  });

  it('closes the quick form with Escape without sending', () => {
    const doc = clone(example);
    doc.can_review = true;
    const m = mockFetch(() => json(500, {}));
    show(ready(parseComparison(doc, RUN)), m.fetch);
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^수정함:/ }));
    fireEvent.keyDown(within(el).getByRole('form', { name: '수정함 판정 기록' }), { key: 'Escape' });
    expect(within(el).queryByRole('form')).toBeNull();
    expect(m.calls).toHaveLength(0);
  });

  it('tells a viewer once that judging needs a role', () => {
    show(ready(parseComparison(example, RUN)));
    const el = card(index(open.finding_id));
    expect(within(el).queryByRole('group', { name: '판정' })).toBeNull();
    expect(within(el).getAllByText(/owner·manager·runner만/)).toHaveLength(1);
  });
});

describe('the link and the fix request of a finding card', () => {
  it('copies the finding address and a self-contained fix request', async () => {
    show(ready(parseComparison(example, RUN)));
    const i = index(open.finding_id);
    const el = actions(card(i));
    fireEvent.click(within(el).getByRole('button', { name: `발견 링크 복사: ${title(i)}` }));
    await within(el).findByText('발견 링크를 복사했습니다.');
    expect(writes).toEqual([href(open.finding_id)]);
    fireEvent.click(within(el).getByRole('button', { name: `수정 요청문 복사: ${title(i)}` }));
    await within(el).findByText(/수정 요청문을 복사했습니다/);
    expect(writes[1]).toContain(`# 수정 요청: ${title(i)}`);
    expect(writes[1]).toContain('- bad/bad.go:14');
    expect(writes[1]).toContain(`- 링크: ${href(open.finding_id)}`);
    // The preview, once opened, shows the same text.
    expect(within(el).queryByLabelText('수정 요청문 미리 보기')).toBeNull();
    fireEvent.click(within(el).getByText('수정 요청문 미리 보기'));
    expect((await within(el).findByLabelText('수정 요청문 미리 보기')).textContent).toBe(writes[1]);
  });

  it('opens the preview to select the text when nothing can be copied', async () => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async () => { throw new Error('denied'); } } });
    show(ready(parseComparison(example, RUN)));
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^수정 요청문 복사:/ }));
    expect((await within(el).findByRole('alert')).textContent).toMatch(/아래에 펼친 글을 선택해 복사하세요/);
    expect(within(el).getAllByRole('status').every(n => n.textContent === '')).toBe(true);
    expect((within(el).getByText('수정 요청문 미리 보기').closest('details') as HTMLDetailsElement).open).toBe(true);
  });

  it('opens and marks the finding the address names, also when its judgement hides it from the list', async () => {
    show(ready(parseComparison(example, RUN)), undefined, reviewed.finding_id);
    const el = screen.getByText(title(index(reviewed.finding_id))).closest('details')!;
    await waitFor(() => expect(el.open).toBe(true));
    expect(el.closest('.report-finding')!.getAttribute('data-linked')).toBe('true');
    expect(within(el).getByText('링크한 발견')).toBeTruthy();
    expect(document.activeElement).toBe(el.querySelector('summary'));
  });
});

describe('a finding link on the report screen', () => {
  const panel = (finding: string) => {
    const m = mockFetch(call => call.url.includes('/comparison') ? json(200, example) : json(200, reportDoc()));
    render(<ReportPanel api={createApi({ fetch: m.fetch })} runID={RUN} finding={finding} findingHref={href} />);
  };

  it('says when this revision has no such finding', async () => {
    panel('fnd_not_here');
    expect((await screen.findByRole('alert')).textContent).toBe(`이 보고서(리비전 ${example.revision})에는 링크한 발견(fnd_not_here)이 없습니다. 다른 실행이나 리비전의 발견이거나 잘못된 링크입니다.`);
  });

  it('opens the linked finding once the report is read', async () => {
    panel(open.finding_id);
    const summary = (await screen.findByText(title(index(open.finding_id)))).closest('summary')!;
    await waitFor(() => expect(document.activeElement).toBe(summary));
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('a finding link in a sectioned report', () => {
  it('opens the section tab and the fold that holds the finding', async () => {
    const copy = structuredClone(sectioned) as Record<string, any>;
    copy.demo = false;
    const r = parseAnalysisReport(copy, copy.run_id);
    const target = r.findings.find(f => f.producer === 'tool')!;
    render(<ReportDocument report={r} links={{ focus: target.id, href }} />);
    const el = await waitFor(() => {
      const found = document.querySelector<HTMLDetailsElement>(`details[data-finding-id="${target.id}"]`);
      expect(found?.open).toBe(true);
      return found!;
    });
    expect(el.closest('.report-finding')!.getAttribute('data-linked')).toBe('true');
    expect(screen.getByRole('tab', { name: /정적 분석/ }).getAttribute('aria-selected')).toBe('true');
  });
});

const reviewable = () => {
  const doc = clone(example);
  doc.can_review = true;
  return doc;
};
// The comparison after the open finding was judged a false positive (hidden from the list).
function judgedComparison() {
  const doc = reviewable();
  const f = doc.findings.find(x => x.finding_id === open.finding_id)!;
  f.current_disposition = 'false_positive';
  f.review_match = 'applied';
  (f as Record<string, unknown>).review = { ...reviewed.review!, finding_id: open.finding_id, run_id: RUN, report_revision: example.revision };
  doc.summary.current.hidden_findings += 1;
  return parseComparison(doc, RUN);
}
// A report whose comparison load is held in state; the test delivers each re-read itself.
function live(fetchImpl: typeof fetch) {
  const api = createApi({ fetch: fetchImpl });
  const reload = vi.fn();
  let set: (load: ComparisonLoad) => void = () => {};
  function Live() {
    const [load, setLoad] = useState<ComparisonLoad>(ready(parseComparison(reviewable(), RUN)));
    set = setLoad;
    return <ReportDocument report={report()} history={{ load, api, reload }} links={{ href }} />;
  }
  render(<Live />);
  return { reload, deliver: (load: ComparisonLoad) => act(() => set(load)) };
}
const saved = /'오탐' 판정을 기록했습니다/;
const liveAnnouncements = () => [...document.querySelectorAll('[role="status"], [role="alert"]')].filter(n => saved.test(n.textContent ?? ''));

describe('the quick judgement around its request', () => {
  it('returns the focus to the button that opened the form on Escape and on cancel', () => {
    show(ready(parseComparison(reviewable(), RUN)));
    const el = actions(card(index(open.finding_id)));
    const opener = within(el).getByRole('button', { name: /^수정함:/ });
    expect(opener.getAttribute('aria-pressed')).toBeNull();
    fireEvent.click(opener);
    expect(opener.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(within(el).getByRole('form'), { key: 'Escape' });
    expect(within(el).queryByRole('form')).toBeNull();
    expect(document.activeElement).toBe(opener);
    fireEvent.click(opener);
    fireEvent.click(within(within(el).getByRole('form')).getByRole('button', { name: '취소' }));
    expect(within(el).queryByRole('form')).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  it('keeps the form and the typed reason after a failed save, and resends with the same key', async () => {
    let reply: Response | 'network' = 'network';
    const m = mockFetch(() => reply);
    const reload = show(ready(parseComparison(reviewable(), RUN)), m.fetch);
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^위험 수용:/ }));
    const form = within(el).getByRole('form', { name: '위험 수용 판정 기록' });
    fireEvent.change(within(form).getByLabelText('사유(선택)'), { target: { value: '내부 전용' } });
    fireEvent.click(within(form).getByRole('button', { name: '판정 기록' }));
    expect(await within(el).findByText(/같은 내용으로 다시 보내면 중복으로 기록되지 않습니다/)).toBeTruthy();
    expect(within(el).getByRole('alert')).toBeTruthy();
    expect((within(form).getByLabelText('사유(선택)') as HTMLTextAreaElement).value).toBe('내부 전용');
    reply = json(201, { version: 1, disposition: 'accepted_risk', fingerprint: open.fingerprint });
    fireEvent.click(within(form).getByRole('button', { name: '판정 기록' }));
    await waitFor(() => expect(m.calls).toHaveLength(2));
    expect(m.calls[1]!.headers['idempotency-key']).toBe(m.calls[0]!.headers['idempotency-key']);
    expect(m.calls[1]!.body).toEqual(m.calls[0]!.body);
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
  });

  it('shows a conflict, keeps the form and re-reads the comparison', async () => {
    const m = mockFetch(() => apiError(409, 'CONFLICT'));
    const reload = show(ready(parseComparison(reviewable(), RUN)), m.fetch);
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^오탐:/ }));
    fireEvent.click(within(within(el).getByRole('form')).getByRole('button', { name: '판정 기록' }));
    expect(await within(el).findByText(/다른 사용자가 먼저 판정을 바꿨습니다/)).toBeTruthy();
    expect(reload).toHaveBeenCalledTimes(1);
    expect(within(el).getByRole('form')).toBeTruthy();
  });

  it('says in the quick form that saving drops the expiry and path scope of the current judgement', () => {
    const doc = reviewable();
    (doc.findings.find(x => x.finding_id === reviewed.finding_id)!.review as Record<string, unknown>).path_prefix = 'bad/';
    show(ready(parseComparison(doc, RUN)));
    fireEvent.click(screen.getByRole('checkbox', { name: /숨긴 발견/ }));
    const el = actions(card(index(reviewed.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^다시 열기:/ }));
    expect(within(within(el).getByRole('form')).getByRole('note').textContent).toBe(
      '지금 판정에는 만료일이나 적용 경로가 있습니다. 여기서 기록하면 만료일과 적용 경로가 없는 판정으로 바뀝니다. 만료일과 적용 경로를 유지하거나 정하려면 아래의 자세한 양식을 쓰세요.');
    cleanup();
    // A judgement without expiry or scope has nothing to lose.
    show(ready(parseComparison(reviewable(), RUN)));
    fireEvent.click(screen.getByRole('checkbox', { name: /숨긴 발견/ }));
    const plain = actions(card(index(reviewed.finding_id)));
    fireEvent.click(within(plain).getByRole('button', { name: /^다시 열기:/ }));
    expect(within(within(plain).getByRole('form')).queryByRole('note')).toBeNull();
  });

  it('waits for the re-read, then reveals the finding where the judgement moved it, announced once', async () => {
    const m = mockFetch(() => json(201, { version: 1, disposition: 'false_positive', fingerprint: open.fingerprint }));
    const { reload, deliver } = live(m.fetch);
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^오탐:/ }));
    fireEvent.click(within(within(el).getByRole('form')).getByRole('button', { name: '판정 기록' }));
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    // Until the re-read arrives the quick buttons wait.
    for (const b of within(within(el).getByRole('group', { name: '판정' })).getAllByRole('button')) expect((b as HTMLButtonElement).disabled).toBe(true);
    expect(liveAnnouncements()).toHaveLength(1);
    // The judged finding is hidden from the list now; it is opened and focused anyway.
    deliver(ready(judgedComparison()));
    const summary = screen.getByText(title(index(open.finding_id))).closest('summary')!;
    await waitFor(() => expect(document.activeElement).toBe(summary));
    expect((summary.parentElement as HTMLDetailsElement).open).toBe(true);
    expect(liveAnnouncements()).toHaveLength(1);
  });

  it('drops the reveal when the re-read fails, so a later retry does not move the page', async () => {
    const m = mockFetch(() => json(201, { version: 1, disposition: 'false_positive', fingerprint: open.fingerprint }));
    const { reload, deliver } = live(m.fetch);
    const el = actions(card(index(open.finding_id)));
    fireEvent.click(within(el).getByRole('button', { name: /^오탐:/ }));
    fireEvent.click(within(within(el).getByRole('form')).getByRole('button', { name: '판정 기록' }));
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    deliver({ state: 'failed', error: { message: 'x', detail: null, requestId: null } });
    // The reader moved on to another finding; the retried comparison must not pull them back.
    const other = example.findings.find(x => x.review_match === 'none' && x.finding_id !== open.finding_id)!;
    const elsewhere = screen.getByText(title(index(other.finding_id))).closest('summary')!;
    elsewhere.focus();
    deliver(ready(judgedComparison()));
    await new Promise(resolve => setTimeout(resolve, 20));
    expect(document.activeElement).toBe(elsewhere);
    expect(screen.queryByText(title(index(open.finding_id)))).toBeNull();
  });
});
