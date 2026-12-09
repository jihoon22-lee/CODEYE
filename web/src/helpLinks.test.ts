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

describe('help links of the three main screens', () => {
  it('each lands on an existing heading of docs/GUIDE.md', () => {
    for (const url of [ko.help.projects, ko.help.run, ko.help.report]) {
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
});
