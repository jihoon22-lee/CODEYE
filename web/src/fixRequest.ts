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

const pick = (labels: Record<string, string>, key: string) => Object.hasOwn(labels, key) ? labels[key]! : key;
const range = (path: string, start: number, end: number) => `${path}:${start === end ? start : `${start}–${end}`}`;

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
  const item = (name: string, value: string | null | undefined) => value ? [`- ${name}: ${value}`] : [];

  out.push(r.heading(f.displayTitle ?? f.title), r.intro);
  section(r.source, [
    ...item(r.project, report.project?.name),
    ...item(r.report, r.reportValue(report.runID, report.revision)),
    ...item(r.finding, f.id),
    ...item(r.link, link),
    ...item(r.snapshot, report.snapshot),
    ...item(r.commit, report.commit),
  ]);

  const places = f.places?.length ? f.places.map(p => range(p.path, p.start, p.end)) : f.locations;
  section(r.where, [...new Set(places)].map(p => `- ${p}`));

  const origin = f.producer ?? 'unknown';
  const dispositions = ko.history.dispositions;
  const judged = f.disposition !== 'open' || (current !== null && current !== 'open');
  section(r.status, [
    `- ${r.validation}: ${pick(t.validation, f.validation)} (${pick(r.validationMeaning, f.validation)})`,
    `- ${r.origin}: ${pick(r.origins, origin)}`,
    `- ${r.severity}: ${pick(t.severity, f.severity)}${f.severityReason ? ` (${f.severityReason})` : ''}`,
    ...(judged ? [`- ${r.disposition}: ${r.dispositionValue(pick(dispositions, f.disposition), current === null ? null : pick(dispositions, current))}`] : []),
    `- ${r.confidence}`,
  ]);

  section(r.problem, f.impact ? [`- ${r.impact}: ${f.impact}`] : []);
  section(r.conditions, f.conditions.map(c => `- ${pick(a.conditions, c.status === '' ? 'other' : c.status)}: ${c.statement}`));

  const evidence: string[] = [];
  for (const c of f.claims) evidence.push(`- ${Object.hasOwn(r.claim, c.kind) ? r.claim[c.kind] : r.claimOther}: ${c.assertion}`);
  for (const e of [...f.evidence.filter(e => !f.counter.includes(e.id)), ...f.evidence.filter(e => f.counter.includes(e.id))]) {
    const where = e.path && e.lines ? ` (${range(e.path, e.lines.start, e.lines.end)})` : e.path ? ` (${e.path})` : '';
    evidence.push(`- ${f.counter.includes(e.id) ? r.counter + ': ' : ''}${e.description}${where}`);
    if (e.excerpt) evidence.push(...fenced(e.excerpt.text));
  }
  section(r.evidence, evidence);
  section(r.limits, f.limitations.map(l => `- ${reasonWithHint(l) ?? l}`));
  section(r.recommendation, f.recommendation ? [f.recommendation] : []);
  section(r.verification, f.verification.filter(v => v.trim() !== '').map(v => `- ${v}`));
  return out.join('\n') + '\n';
}
