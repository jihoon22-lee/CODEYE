import { useState } from 'react';
import { label } from '../format';
import { assessmentKo as k } from '../locales/assessment-ko';
import { analysisKo as t } from '../locales/analysis-ko';
import { CommandRefs, SavedScreen } from './Commands';
import { ResultState, useAnalysis } from './context';
import type { AppCheck, ChecklistItem, ReviewCheck, StagedAnalysis } from './model';
import { Place } from './Problems';
import { ProblemLinks } from './Promises';

const m = t.implementation;
type Filter = 'all' | 'broken' | 'noTest';
const FILTERS: Record<Filter, (c: ChecklistItem) => boolean> = {
  all: () => true, broken: c => c.level === 'broken', noTest: c => c.test.result === 'no_test',
};

// The checklist: per item what the code review, the tests and using the app said, on one row. A row
// opens to how it was checked and what came out.
export function Implementation({ reveal }: { reveal?: { id: string } }) {
  const { analysis } = useAnalysis();
  const [filter, setFilter] = useState<Filter>('all');
  const r = analysis.results.implementation;
  const labels = analysis.assessment ? k.level : m.level;
  const rows = analysis.checklist.filter(c => FILTERS[filter](c) || c.id === reveal?.id);
  if (analysis.checklist.length === 0) return <p className="an-empty">{m.none}</p>;
  return <>
    {analysis.assessment && r.broken > 0 && <p>{k.checkReason}</p>}
    <dl className="an-counts">
      <div><dt>{labels.works}</dt><dd>{r.works}</dd></div>
      <div><dt>{labels.broken}</dt><dd>{r.broken}</dd></div>
      <div><dt>{labels.unchecked}</dt><dd>{r.unchecked}</dd></div>
    </dl>
    <div className="an-filter" role="group" aria-label={m.filter}>{(Object.keys(FILTERS) as Filter[]).map(key =>
      <button key={key} type="button" className="btn btn-sm" aria-pressed={filter === key} onClick={() => setFilter(key)}>{analysis.assessment && key === 'broken' ? labels.broken : m[key]}</button>)}</div>
    <div className="an-checklist">
      <p className="an-checklist-head" aria-hidden="true"><span>{m.item}</span><span>{analysis.assessment ? k.checked : m.state}</span><span>{m.code}</span><span>{m.test}</span><span>{m.app}</span></p>
      {rows.length === 0 ? <p className="an-empty">{m.noneMatch}</p>
        : <ul className="an-checklist-rows">{rows.map(c => <li key={c.id}><ChecklistRow c={c} /></li>)}</ul>}
    </div>
  </>;
}

// The two reviews of an item as one word: a problem in either, else not seen in either, else clear.
export function reviewResult(c: ChecklistItem): string {
  const both = [c.errors.result, c.security.result];
  return both.includes('problem') ? 'problem' : both.includes('not_tried') ? 'not_tried' : 'clear';
}

// What the load stage saw of an item, which the implementation level counts too: its value after
// changes made together and its data after a restart.
function loadChecks(analysis: StagedAnalysis, id: string): AppCheck[] {
  const records = analysis.stages.find(s => s.id === 'load')?.records ?? {};
  const text = (v: unknown) => typeof v === 'string' && v !== '' ? v : undefined;
  return ['concurrent_checks', 'restart_checks'].flatMap(name => (records[name] ?? []).filter(row => row.checklist_id === id).map((row, i) => ({
    id: text(row.id) ?? `${name}-${i}`, result: text(row.result) ?? '', action: `${label(t.records, name)}: ${text(row.action) ?? text(row.stored) ?? ''}`,
    expected: text(row.expected), actual: text(row.actual), note: text(row.note),
    commands: Array.isArray(row.evidence) ? row.evidence.map(String) : [],
  })));
}

function ChecklistRow({ c }: { c: ChecklistItem }) {
  const { analysis } = useAnalysis();
  const load = loadChecks(analysis, c.id);
  return <details data-checklist={c.id}>
    <summary>
      <span className="an-check-name"><b>{c.name}</b> <span className="an-kind">{label(m.kinds, c.kind)}</span></span>
      <span data-label={analysis.assessment ? k.checked : m.state}><ResultState value={c.level} labels={analysis.assessment ? k.level : m.level} /></span>
      <span data-label={m.code}><ResultState value={reviewResult(c)} labels={m.review} /></span>
      <span data-label={m.test}><ResultState value={c.test.result} labels={m.testResult} /></span>
      <span data-label={m.app}><ResultState value={c.app.result} labels={m.appResult} /></span>
    </summary>
    <div className="an-check-body">
      <dl className="an-rows">
        <div className="an-row"><dt>{m.howToCheck}</dt><dd>{c.howToCheck}</dd></div>
        <div className="an-row"><dt>{m.code}</dt><dd><Place at={c.location} />
          <ReviewLine name={m.errors} check={c.errors} /><ReviewLine name={m.security} check={c.security} /></dd></div>
        <div className="an-row"><dt>{m.test}</dt><dd><TestLine c={c} /></dd></div>
        <div className="an-row"><dt>{m.app}</dt><dd>{c.app.checks.length === 0 ? <ResultState value={c.app.result} labels={m.appResult} />
          : <ul className="an-tried">{c.app.checks.map(x => <li key={x.id}><AppLine x={x} /></li>)}</ul>}</dd></div>
        {load.length > 0 && <div className="an-row"><dt>{t.stages.load}</dt><dd><ul className="an-tried">{load.map(x => <li key={x.id}><AppLine x={x} labels={t.values.result} /></li>)}</ul></dd></div>}
        {c.findings.length > 0 && <div className="an-row"><dt>{m.problems}</dt><dd><ProblemLinks ids={c.findings} /></dd></div>}
      </dl>
    </div>
  </details>;
}

export function ReviewLine({ name, check }: { name: string; check: ReviewCheck }) {
  return <p><b>{name}</b> <ResultState value={check.result} labels={m.review} /> {check.note}</p>;
}
export function TestLine({ c }: { c: ChecklistItem }) {
  return <>
    <p><ResultState value={c.test.result} labels={m.testResult} /> {c.test.origin && <span className="an-kind">{label(m.origin, c.test.origin)}</span>} {c.test.path && <code>{c.test.path}</code>}</p>
    {c.test.note && <p>{c.test.note}</p>}
    <CommandRefs ids={c.test.commands} />
  </>;
}
// screens: false where the stage shows its saved screens together.
export function AppLine({ x, screens = true, labels = m.appResult }: { x: AppCheck; screens?: boolean; labels?: Record<string, string> }) {
  const { commands } = useAnalysis();
  const screen = screens && x.screen ? commands.get(x.screen)?.screen : undefined;
  return <>
    <p><ResultState value={x.result} labels={labels} /> {x.action}</p>
    {(x.expected || x.actual) && <dl className="an-expected">
      {x.expected && <div><dt>{m.expected}</dt><dd>{x.expected}</dd></div>}
      {x.actual && <div><dt>{m.actual}</dt><dd>{x.actual}</dd></div>}
    </dl>}
    {x.note && <p>{x.note}</p>}
    {screen && <SavedScreen file={screen} alt={x.action ?? x.id} />}
    <CommandRefs ids={x.commands} />
  </>;
}
