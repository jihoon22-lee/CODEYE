import { useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { AnalysisReport, Finding } from './analysisReport';
import { reportKo as t } from './locales/report-ko';
import { reportSearchKo as s } from './locales/report-search-ko';
import type { Citation } from './parseReportSections';
import { documentComparisonHeading } from './reportDocumentGroups';
import './ReportSearch.css';

export type ReportSearchTarget =
  | { kind: 'comparison'; index: number }
  | { kind: 'finding'; id: string; section: 'static_analysis' | 'code_review' | 'findings' };

type SearchEntry = {
  target: ReportSearchTarget;
  title: string;
  section: string;
  places: string[];
  heading: string;
  original?: string;
  locations: string;
  text: string;
};

const pageSize = 8;

function normalize(value: string) {
  return value.normalize('NFKC').toLowerCase();
}

function normalizedTitle(value: string) {
  return normalize(value).trim().replace(/\s+/g, ' ');
}

function entry(target: ReportSearchTarget, title: string, section: string, locations: string[], details: string[], original?: string): SearchEntry {
  return {
    target, title, section, places: locations,
    heading: normalizedTitle(title), original: original && normalizedTitle(original),
    locations: normalize(locations.join('\n')), text: normalize(details.join('\n')),
  };
}

function searchEntries(report: AnalysisReport, listName?: (finding: Finding) => string | undefined): SearchEntry[] {
  const { sections, includesCode } = report;
  const citations = new Map(sections?.documents.citations.map(c => [c.id, c]));
  const codeReview = new Set(sections?.codeReview.findings);
  const rules = new Map(report.observations.map(o => [o.id, o.rule]));
  const entries = sections?.documents.comparisons.map((row, index) => {
    const workflowRefs = row.workflow ? [row.workflow.read, row.workflow.change, row.workflow.test] : [];
    const refs = [...new Set([...row.documentRefs, ...row.codeRefs, ...(row.additional?.codeRefs ?? []), ...workflowRefs])]
      .map(id => citations.get(id)).filter((c): c is Citation => !!c);
    return entry({kind: 'comparison', index}, documentComparisonHeading(row, index, includesCode !== false),
      t.sections.titles.documents, refs.flatMap(c => [c.path, ...(c.directivePath ? [c.directivePath] : [])]),
      [t.reading.comparisonStatus[row.status] ?? s.comparison, ...(includesCode ? [row.reason, row.additional?.reason ?? '', ...refs.map(c => c.excerpt?.text ?? '')] : [])]);
  }) ?? [];
  const cases = new Map(report.analysis?.assessment?.cases.map(c => [c.finding, c]));
  for (const f of report.findings) {
    const row = cases.get(f.id);
    const section = !sections ? 'findings' : codeReview.has(f.id) ? 'code_review' : 'static_analysis';
    const ruleNames = f.observations.flatMap(id => rules.get(id) ?? []);
    const locations = [...new Set([...f.locations, ...f.evidence.flatMap(e => e.path ?? [])])];
    const placeAndRules = [...locations, ...ruleNames];
    entries.push(entry({ kind: 'finding', id: f.id, section }, row?.text?.heading ?? f.displayTitle ?? f.title, listName?.(f) ?? (section === 'findings' ? t.findings : t.sections.titles[section]),
      placeAndRules, includesCode ? [f.impact, f.recommendation, ...f.conditions.map(c => c.statement),
        ...(row?.text ? [f.title, row.text.topic, row.text.impact, row.text.cause, row.text.action, row.text.verify] : []),
        ...(row?.trials.flatMap(q => [q.condition, q.expected, q.actual ?? '', q.control, q.controlActual ?? '']) ?? []),
        ...(row?.dissent.map(o => o.note) ?? []),
        ...f.claims.map(c => c.assertion), ...f.evidence.map(e => e.excerpt?.text ?? '')] : [],
      includesCode && row?.text ? f.title : undefined));
  }
  return entries;
}

function matchingEntries(entries: SearchEntry[], terms: string[]) {
  const query = terms.join(' ');
  return entries.flatMap(e => {
    // Enter opens the first result. A complete title wins even when the
    // editor has given the finding a different heading in the summary.
    const exact = e.heading === query ? 2 : e.original === query ? 1 : 0;
    let rank = 0;
    for (const word of terms) {
      if (e.heading.includes(word)) rank += 3;
      else if (e.locations.includes(word)) rank += 2;
      else if (e.text.includes(word)) rank++;
      else return [];
    }
    return [{ entry: e, exact, rank }];
  }).sort((a, b) => b.exact - a.exact || b.rank - a.rank).map(r => r.entry);
}

export function focusReportFinding(container: HTMLElement | null | undefined, id: string) {
  const finding = [...container?.querySelectorAll<HTMLDetailsElement>('details[data-finding-id]') ?? []]
    .find(node => node.dataset.findingId === id);
  if (!finding) return;
  finding.open = true;
  focusReportSearchLocation(finding.querySelector('summary'));
}

export function focusReportSearchLocation(target: HTMLElement | null | undefined) {
  for (let parent = target?.parentElement; parent; parent = parent.parentElement) {
    if (parent instanceof HTMLDetailsElement) parent.open = true;
  }
  target?.focus({ preventScroll: true });
  target?.scrollIntoView?.({ block: 'start' });
}

// listName: where this report lists a finding, when not in the section its kind belongs to.
export function ReportSearch({ report, navigate, listName }: { report: AnalysisReport; navigate: (target: ReportSearchTarget) => void; listName?: (finding: Finding) => string | undefined }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [visible, setVisible] = useState(pageSize);
  const trigger = useRef<HTMLButtonElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const entries = useMemo(() => open ? searchEntries(report, listName) : [], [open, report, listName]);
  const terms = normalize(query).trim().split(/\s+/).filter(Boolean);
  const hits = open && terms.length > 0 ? matchingEntries(entries, terms) : [];

  useLayoutEffect(() => {
    if (open) input.current?.focus();
  }, [open]);

  const jump = (target: ReportSearchTarget) => {
    setOpen(false);
    navigate(target);
  };
  return (
    <div className="report-search" onKeyDown={e => {
      if (open && e.key === 'Escape' && !e.nativeEvent.isComposing) {
        e.preventDefault();
        setOpen(false);
        trigger.current?.focus();
      }
    }}>
      <button ref={trigger} type="button" className="btn btn-sm btn-ghost-primary report-search-toggle"
        aria-expanded={open} aria-controls={id} aria-label={s.title} onClick={() => setOpen(!open)}>
        <span className="report-search-label">{s.title}</span><span className="report-search-icon" aria-hidden="true" />
      </button>
      <div id={id} hidden={!open}>
        {open && <>
          <form role="search" aria-label={s.title} onSubmit={e => {
            e.preventDefault();
            if (hits.length > 0) jump(hits[0].target);
          }}>
            <label htmlFor={id + '-input'} className="visually-hidden">{s.query}</label>
            <input ref={input} id={id + '-input'} type="search" autoComplete="off" maxLength={256} value={query}
              placeholder={s.query} onChange={e => { setQuery(e.target.value); setVisible(pageSize); }} />
          </form>
          <p className="report-search-count" role="status">{terms.length > 0 ? hits.length ? s.count(hits.length) : s.empty : ''}</p>
          {hits.length > 0 && <ul className="report-search-results">
            {hits.slice(0, visible).map(({target, title, section, places}) => {
              const place = places.find(name => terms.some(word => normalize(name).includes(word))) ?? places[0];
              return <li key={target.kind === 'finding' ? 'finding-' + target.id : 'comparison-' + target.index}>
                <button type="button" className="btn btn-ghost-primary report-search-result" onClick={() => jump(target)}>
                  <strong>{title}</strong>
                  <small>{section}{place && <> · <code>{place}</code></>}</small>
                </button>
              </li>;
            })}
          </ul>}
          {visible < hits.length && <button type="button" className="btn btn-sm btn-ghost-primary" onClick={() => setVisible(visible + pageSize)}>{s.more}</button>}
        </>}
      </div>
    </div>
  );
}
