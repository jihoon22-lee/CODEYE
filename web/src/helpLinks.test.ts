import { describe, expect, it } from 'vitest';
import { ko } from './locales/ko';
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

  it('the report section carries the reading guide the overview no longer shows', () => {
    const text = section(ko.help.report);
    for (const state of ['unreviewed', 'inconclusive', 'refuted', 'supported', 'reproduced']) expect(text).toContain(reportKo.validation[state]);
    for (const words of ['도구 진단', '모델 후보', '분석 공백']) expect(text).toContain(words);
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
});
