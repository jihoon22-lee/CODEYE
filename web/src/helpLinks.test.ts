import { describe, expect, it } from 'vitest';
import { ko } from './locales/ko';
import { checklistKo } from './locales/checklist-ko';
import { reportKo } from './locales/report-ko';
import guide from '../../docs/GUIDE.md?raw';

// The help links of the project list, the run screen and the report land on a heading of the guide,
// and the explanation the screen no longer shows is written at that heading.

// The anchor a Markdown heading gets on the repository host: lower case, punctuation dropped,
// spaces as hyphens.
const slug = (heading: string) => heading.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s/g, '-');

const sections = new Map<string, string>();
{
  let current: string | null = null;
  for (const line of guide.split('\n')) {
    const heading = /^#{2,3} (.+)$/.exec(line);
    if (heading) { current = slug(heading[1]!); sections.set(current, ''); continue; }
    if (current) sections.set(current, sections.get(current) + line + '\n');
  }
}
const anchorOf = (url: string) => decodeURIComponent(new URL(url).hash.slice(1));
const section = (url: string) => sections.get(anchorOf(url)) ?? '';

// Every screen's link: each key of ko.help except the link's own label.
const links = Object.entries(ko.help).filter(([key]) => key !== 'label').map(([key, url]) => [key, url as string] as const);

describe('help links of the screens', () => {
  it('each lands on an existing heading of docs/GUIDE.md', () => {
    expect(links.length).toBeGreaterThan(3);
    for (const [, url] of links) {
      expect(new URL(url).pathname.endsWith('/docs/GUIDE.md')).toBe(true);
      expect([...sections.keys()]).toContain(anchorOf(url));
    }
  });

  it('the project list section says what the field takes, including branch and pull request addresses', () => {
    const text = section(ko.help.projects);
    for (const words of ['절대 경로', 'Git 주소', '/tree/', '/pull/', '보고서']) expect(text).toContain(words);
  });

  it('the run screen section explains the queue and the estimate', () => {
    const text = section(ko.help.run);
    for (const words of ['대기열', '추정']) expect(text).toContain(words);
  });

  it('the report section says what each result item answers and what a stage state means', () => {
    const text = section(ko.help.report);
    for (const words of ['에러', '취약점', '구현 수준', '문서와 구현 차이', '보강할 부분', '못 한 것과 이유', '재현됨', '했음 · 일부 · 못 함 · 해당 없음', '단계별 기록']) expect(text).toContain(words);
  });

  it('the section of reports made without the stages carries the reading guide the overview no longer shows', () => {
    const text = section(ko.help.earlierReport);
    for (const state of ['unreviewed', 'inconclusive', 'refuted', 'supported', 'reproduced']) expect(text).toContain(reportKo.validation[state]);
    for (const words of ['도구 진단', 'AI 후보', '분석 공백', '참고']) expect(text).toContain(words);
    // The static analysis page's note on the rule tables (TC-1081).
    for (const words of ['억제되지 않은 진단', '언어·분석기·규칙', '도구가 보고한 값', '독립 경로', '토큰 흐름이 반복되는 블록을 쌍으로', '같은 공백과 세부를 한 행으로']) expect(text).toContain(words);
  });

  // TC-1081: the explanation each remaining screen no longer shows is in the section its link opens.
  it('the tools section says CODEYE installs nothing, how to find a tool again and how to connect a private repository', () => {
    const text = section(ko.help.tools);
    for (const words of ['설치하지 않는다', '내 프로젝트', 'codeye up', '다시 시도', 'github.token_env', '읽기 권한']) expect(text).toContain(words);
  });

  it('the diagnostic file section says what the diagnostic checks', () => {
    const text = section(ko.help.doctor);
    for (const words of ['작업 디스크', '데이터베이스', '분석 도구', 'codeye doctor']) expect(text).toContain(words);
  });

  it('the run history section says what the list holds, and how the trend counts', () => {
    expect(ko.help.trend).toBe(ko.help.runs);
    const text = section(ko.help.runs);
    for (const words of ['요청한 분석', '최근 것이 위', '다른 실행과 비교', '게시할 때의 값', '비교 기준이 바뀌면', '양쪽이 모두 살펴본 항목만 세고', '세지 않은 수']) expect(text).toContain(words);
  });

  it('the members and audit section says who sees the log, what it holds and that it cannot be changed', () => {
    expect(ko.help.audit).toBe(ko.help.members);
    const text = section(ko.help.audit);
    for (const words of ['내 역할', '변경과 보고서 조회 기록', '최신 기록부터', '서버 전체의 감사 기록', '지우거나 고칠 수 없다']) expect(text).toContain(words);
  });

  it('the checklist section says who changes the list and what the next analysis does with each change', () => {
    const text = section(ko.help.checklist);
    for (const words of [checklistKo.add, checklistKo.editShort, checklistKo.removeShort, checklistKo.restoreShort, checklistKo.recipes, '소유자와 관리 담당', '다음 분석', '다시 만들지 않는다', '실패했을 때만', '이름만']) expect(text).toContain(words);
  });

  it('the rename, archive and delete section says what archiving does', () => {
    const text = section(ko.help.manage);
    for (const words of ['기본 목록에서 숨겨진다', '새 분석', '끝까지 진행된다', '보관 풀기', '예약']) expect(text).toContain(words);
  });

  it('the administrator tabs open the sections that say what the removed lines said', () => {
    const service = section(ko.help.adminService);
    for (const words of ['관리자가 시작한 분석은', '다음 분석부터', '만료 30일 안이면 경고', '자동 복구', '실패는 복구됨으로 보이지 않는다', 'systemctl --user start codeye']) expect(service).toContain(words);
    const runtimes = section(ko.help.adminRuntimes);
    for (const words of ['서비스 머신', '다음 로컬 분석부터']) expect(runtimes).toContain(words);
    expect(section(ko.help.adminOpenCode)).toContain('분석에 사용할 OpenCode를 연결한다');
    expect(section(ko.help.adminOpenCode)).toContain('자체 서빙 모델은 주소가 설정된 설정 파일을 쓴다');
    const providers = section(ko.help.adminProviders);
    for (const words of ['저장소를 받을 수 있는 Git 호스트', 'GitHub Enterprise Server로 등록한다', '모든 사용자가 쓸 수 있다', '토큰 값은 어디에도 보이지 않는다', '1분에 한 번', '읽기 요청만', '시험 이슈를 만들지 않는다', '30초']) expect(providers).toContain(words);
    expect(section(ko.help.adminAudit)).toContain('서버 전체의 감사 기록');
    expect(section(ko.help.adminUsers)).toContain('사용자 비활성화');
  });

  it('the account link opens how to make and use a personal token', () => {
    const text = section(ko.help.account);
    for (const words of ['토큰', '내가 소유한 프로젝트', '다시 보이지 않는다', '저장하고 확인']) expect(text).toContain(words);
  });
});
