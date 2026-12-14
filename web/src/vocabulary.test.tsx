// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import withSlices from '../../examples/report-slices.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { ko } from './locales/ko';
import { reportKo as t } from './locales/report-ko';

// One name per thing on every screen (docs/REPORT.md#용어). The replaced names must not come
// back on the report screen, and the current ones are there.
const retired = ['코드 분석(모델 검토)', '모델 검토', '모델 조사', '구조·중복 지표', '환경 분석', '문서 분석', '분석기 실행', '소스 사본 준비',
  '근거 있음', '미검증', '반증됨', '품질 판정', '사람 판정', '조치 항목', '원시 도구 관찰',
  // TC-1396: the wording that explained or negated instead of naming.
  '부차 경로', '반증 검토', '결함 아님', '0건 통과 아님', '0건은 통과가 아님', '계획 미확정', '세부 단계 미기록', '주요 코드 조치', '모델에 보낸 파일'];
const current = ['AI 코드 검토', 'AI 코드 검토 범위', '구조·중복', '비밀정보', '분석 공백', '정적 분석', '먼저 확인할 항목', '참고'];

afterEach(cleanup);

describe('names on the report screen', () => {
  for (const [name, doc] of [['report.json', sectioned], ['report-slices.json', withSlices]] as const) {
    it(`uses the current names in ${name}, on every section tab`, () => {
      const copy = structuredClone(doc) as Record<string, any>;
      copy.demo = false; // a demo report is refused by the screen; the content is the builder's
      render(<ReportDocument report={parseAnalysisReport(copy, copy.run_id)} />);
      let text = document.body.textContent ?? '';
      for (const tab of screen.queryAllByRole('tab')) {
        fireEvent.click(tab);
        text += document.body.textContent ?? '';
      }
      expect(retired.filter(old => text.includes(old))).toEqual([]);
      expect(current.filter(n => !text.includes(n))).toEqual([]);
    });
  }

  it('names the sections, the stages, the menu and the tabs from the glossary', () => {
    expect(t.sections.titles).toMatchObject({ environment: '환경', documents: '문서', static_analysis: '정적 분석', metrics: '구조·중복', secrets: '비밀정보', code_review: 'AI 코드 검토', gaps: '분석 공백' });
    expect(ko.stages.names).toMatchObject({ source: '소스 준비', environment: '환경', documents: '문서', static_analysis: '정적 분석', code_review: 'AI 코드 검토', report: '보고서 작성' });
    expect(ko.nav.projects).toBe('프로젝트');
    expect(ko.accounts.tabs).toMatchObject({ run: '분석', runs: '실행 기록', manage: '설정' });
  });
});

// Every sentence of the web's own texts is in 합니다체 (docs/REPORT.md#문체); labels end in a
// noun or in 음/함/됨. The check reads the string literals of the locale files.
const locales = import.meta.glob('./locales/*.ts', { eager: true, query: '?raw', import: 'default' }) as Record<string, string>;
const plain = /[가-힣]*[가-힣]다(?=[.!?]|$|\s*[()])/gu;
const plainWords = (text: string) => [...text.matchAll(plain)].map(m => m[0]).filter(w => !w.endsWith('니다'));

describe('tone of the web texts', () => {
  it('finds plain endings and lets polite endings and labels through', () => {
    expect(plainWords('검사했다.')).toEqual(['검사했다']);
    expect(plainWords('결과가 없다(참고)')).toEqual(['없다']);
    expect(plainWords('검사했습니다. 결과가 없음 · 기다리다 끝난 작업 · 다시 시도하세요.')).toEqual([]);
  });

  it('has no plain endings in the locale files', () => {
    expect(Object.keys(locales).length).toBeGreaterThan(5);
    const found: string[] = [];
    for (const [file, source] of Object.entries(locales)) {
      for (const m of source.matchAll(/'((?:[^'\\\n]|\\.)*)'|`((?:[^`\\]|\\.)*)`/g)) {
        const literal = m[1] ?? m[2] ?? '';
        for (const w of plainWords(literal)) found.push(`${file}: ${w} in ${literal.slice(0, 60)}`);
      }
    }
    expect(found).toEqual([]);
  });
});
