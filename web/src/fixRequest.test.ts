import { describe, expect, it } from 'vitest';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport, type AnalysisReport } from './analysisReport';
import { fixRequestText } from './fixRequest';

function report(): AnalysisReport {
  const copy = structuredClone(sectioned) as Record<string, any>;
  copy.demo = false; // a demo report is refused by the screen; the content is the builder's
  return parseAnalysisReport(copy, copy.run_id);
}
const find = (r: AnalysisReport, id: string) => r.findings.find(f => f.id === id)!;

describe('the fix request of a finding', () => {
  it('carries what, where, the snapshot and the checks of a tool diagnostic, kept apart from AI candidates', () => {
    const r = report();
    const f = r.findings.find(x => x.producer === 'tool')!;
    const text = fixRequestText({ report: r, finding: f, link: 'https://codeye.example/#/projects/p/runs/r/findings/' + f.id });
    expect(text.startsWith(`# 수정 요청: ${f.displayTitle ?? f.title}\n`)).toBe(true);
    expect(text).toContain(`- 보고서: 실행 ${r.runID} · 리비전 ${r.revision}`);
    expect(text).toContain(`- 발견 ID: ${f.id}`);
    expect(text).toContain(`- 고정 입력(스냅샷): ${r.snapshot}`);
    expect(text).toContain('- 링크: https://codeye.example/#/projects/p/runs/r/findings/' + f.id);
    const place = f.places![0]!;
    expect(text).toContain(`- ${place.path}:${place.start === place.end ? place.start : `${place.start}–${place.end}`}`);
    expect(text).toContain('- 출처 구분: 도구 진단: 정적 분석 도구가 보고한 진단');
    expect(text).toContain('- 검증: 미검증 (아직 검증하지 않음)');
    expect(text).not.toContain('AI 코드 검토 후보');
    expect(text).toContain('모델의 확신은 측정한 정확도가 아닙니다');
    for (const step of f.verification) expect(text).toContain(`- ${step}`);
    // The identity digest is not on the report screen, so not in the request either.
    expect(text).not.toContain(f.fingerprint!);
    // No judgement recorded: no judgement line.
    expect(text).not.toContain('사람 판정');
  });

  it('names an AI code review candidate and its verification outcome', () => {
    const r = report();
    const supported = find(r, 'review_interpret_1');
    const text = fixRequestText({ report: r, finding: supported });
    expect(text).toContain('- 출처 구분: AI 코드 검토 후보: 모델이 코드를 읽고 낸 후보');
    expect(text).toContain('- 검증: 근거 있음 (검증에서 인용한 코드로 근거를 확인함(실행으로 재현하지는 않음))');
    const refuted = find(r, 'review_investigate_1');
    expect(fixRequestText({ report: r, finding: refuted })).toContain('- 검증: 반증됨 (검증에서 반증됨(고칠 필요가 없을 수 있음))');
  });

  it('is the same text for the same input and shows both judgements when they differ', () => {
    const r = report();
    const f = r.findings[0]!;
    expect(fixRequestText({ report: r, finding: f })).toBe(fixRequestText({ report: r, finding: f }));
    const judged = fixRequestText({ report: r, finding: { ...f, disposition: 'false_positive' }, current: 'open' });
    expect(judged).toContain('- 사람 판정: 게시 시점 오탐 · 현재 열림');
  });

  it('fences stored code so its backticks cannot close the block', () => {
    const r = report();
    const f = r.findings[0]!;
    const code = { id: 'ev_code', kind: 'code', description: '발췌', path: 'a.md', lines: { start: 1, end: 1 }, excerpt: { start: 1, end: 1, text: '```js' } };
    const text = fixRequestText({ report: r, finding: { ...f, evidence: [code], counter: [] } });
    expect(text).toContain('- 발췌 (a.md:1)\n````\n```js\n````');
  });
});
