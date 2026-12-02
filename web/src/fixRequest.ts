import type { AnalysisReport, Finding } from './analysisReport';
import { fixRequestKo as r } from './locales/finding-actions-ko';
import { ko } from './locales/ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { reportKo as t } from './locales/report-ko';
import { reasonWithHint } from './reasonHints';

// The text a developer pastes into a coding assistant or an issue to fix one finding. It is built
// here only, from the report's structured fields and the fixed labels of the locale file: no model
// call and no sentence of its own beyond the labels. It holds what the report screen shows of the
// finding, nothing else (the report already leaves secrets out). The verification state keeps the
// tool diagnostic, the AI code review candidate and the verification outcome apart.

export type FixRequestInput = {
  report: AnalysisReport;
  finding: Finding;
  // The shareable address of the finding, when the screen has one.
  link?: string;
  // The project's current judgement from the comparison; null when it is not known.
  current?: string | null;
};

// Stored text goes into the request as one line: a stored line break followed by "## " or a code
// fence would otherwise start a section or a block of its own in the pasted Markdown.
export const oneLine = (text: string) => text.replace(/\s+/gu, ' ').trim();
// The recommendation keeps its paragraphs (blank lines), each made one line; a paragraph that would
// open a heading or a fence starts with a backslash, so Markdown shows it as text.
export function paragraphs(text: string): string[] {
  return text.split(/\n[^\S\n]*\n\s*/u).map(oneLine).filter(p => p !== '')
    .map(p => /^(#|`{3}|~{3})/u.test(p) ? '\\' + p : p);
}
const pick = (labels: Record<string, string>, key: string) => Object.hasOwn(labels, key) ? labels[key]! : oneLine(key);
const range = (path: string, start: number, end: number) => `${oneLine(path)}:${start === end ? start : `${start}–${end}`}`;

// A Markdown fence longer than any run of backticks in the text, so stored code cannot close it.
function fenced(text: string): string[] {
  const longest = Math.max(0, ...[...text.matchAll(/`+/g)].map(m => m[0].length));
  const fence = '`'.repeat(Math.max(3, longest + 1));
  return [fence, text, fence];
}

export function fixRequestText({ report, finding: f, link, current = null }: FixRequestInput): string {
  const out: string[] = [];
  const blank = () => { if (out.length && out[out.length - 1] !== '') out.push(''); };
  const section = (heading: string, lines: string[]) => {
    if (lines.length === 0) return;
    blank();
    out.push(heading, ...lines);
  };
  const item = (name: string, value: string | null | undefined) => value ? [`- ${name}: ${oneLine(value)}`] : [];

  out.push(r.heading(oneLine(f.displayTitle ?? f.title)), r.intro);
  section(r.source, [
    ...item(r.project, report.project?.name),
    ...item(r.report, r.reportValue(report.runID, report.revision)),
    ...item(r.finding, f.id),
    ...item(r.link, link),
    ...item(r.snapshot, report.snapshot),
    ...item(r.commit, report.commit),
  ]);

  const places = f.places?.length ? f.places.map(p => range(p.path, p.start, p.end)) : f.locations.map(oneLine);
  section(r.where, [...new Set(places)].map(p => `- ${p}`));

  const origin = f.producer ?? 'unknown';
  const dispositions = ko.history.dispositions;
  const judged = f.disposition !== 'open' || (current !== null && current !== 'open');
  section(r.status, [
    `- ${r.validation}: ${pick(t.validation, f.validation)} (${pick(r.validationMeaning, f.validation)})`,
    `- ${r.origin}: ${pick(r.origins, origin)}`,
    `- ${r.severity}: ${pick(t.severity, f.severity)}${f.severityReason ? ` (${oneLine(f.severityReason)})` : ''}`,
    ...(judged ? [`- ${r.disposition}: ${r.dispositionValue(pick(dispositions, f.disposition), current === null ? null : pick(dispositions, current))}`] : []),
    `- ${r.confidence}`,
  ]);

  section(r.problem, f.impact ? [`- ${r.impact}: ${oneLine(f.impact)}`] : []);
  section(r.conditions, f.conditions.map(c => `- ${pick(a.conditions, c.status === '' ? 'other' : c.status)}: ${oneLine(c.statement)}`));

  const evidence: string[] = [];
  for (const c of f.claims) evidence.push(`- ${Object.hasOwn(r.claim, c.kind) ? r.claim[c.kind] : r.claimOther}: ${oneLine(c.assertion)}`);
  for (const e of [...f.evidence.filter(e => !f.counter.includes(e.id)), ...f.evidence.filter(e => f.counter.includes(e.id))]) {
    const where = e.path && e.lines ? ` (${range(e.path, e.lines.start, e.lines.end)})` : e.path ? ` (${oneLine(e.path)})` : '';
    evidence.push(`- ${f.counter.includes(e.id) ? r.counter + ': ' : ''}${oneLine(e.description)}${where}`);
    if (e.excerpt) evidence.push(...fenced(e.excerpt.text));
  }
  section(r.evidence, evidence);
  section(r.limits, f.limitations.map(l => `- ${oneLine(reasonWithHint(l) ?? l)}`));
  const advice = paragraphs(f.recommendation);
  section(r.recommendation, advice.flatMap((p, i) => i === 0 ? [p] : ['', p]));
  section(r.verification, f.verification.map(oneLine).filter(v => v !== '').map(v => `- ${v}`));
  return out.join('\n') + '\n';
}
