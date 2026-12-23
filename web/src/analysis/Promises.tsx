import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import type { ReportHistory } from '../ReportParts';
import { CommandRefs } from './Commands';
import { ResultState, useAnalysis } from './context';
import { PROMISE_RESULTS, type DocPromise } from './model';
import { ProblemList, PromisePlaces } from './Problems';

const d = t.promise;

// The document gaps: the problems of this item, then every promise with its comparison. A promise
// whose problem is listed under another item (an error, a vulnerability) leads there.
export function DocGap({ history }: { history?: ReportHistory }) {
  const { analysis } = useAnalysis();
  const r = analysis.results.doc_gap;
  return <>
    {r.findings.length > 0 && <h6>{d.problems}</h6>}
    <ProblemList item="doc_gap" history={history} />
    <h6 id="analysis-promises" tabIndex={-1}>{d.title}</h6>
    <PromiseCounts />
    <PromiseList />
  </>;
}

function PromiseCounts() {
  const { analysis } = useAnalysis();
  const counts = analysis.results.doc_gap.promises;
  if (!counts || analysis.promises.length === 0 && !counts.outsideChange) return null;
  return <dl className="an-counts">{PROMISE_RESULTS.map(k => <div key={k}><dt>{d.results[k]}</dt><dd>{counts[k]}</dd></div>)}
    {!!counts.outsideChange && <div data-promises="outside"><dt>{d.outsideChange}</dt><dd>{counts.outsideChange}</dd></div>}</dl>;
}

export function PromiseList() {
  const { analysis } = useAnalysis();
  if (analysis.promises.length === 0) return <p className="an-empty">{analysis.results.doc_gap.promises?.outsideChange ? d.noneInChange : d.none}</p>;
  const met = analysis.promises.filter(x => x.result === 'met');
  const rest = analysis.promises.filter(x => x.result !== 'met');
  const count = analysis.results.doc_gap.promises?.met;
  return <>
    {rest.length > 0 && <ul className="an-promises">{rest.map(x => <li key={x.id}><PromiseRow promise={x} /></li>)}</ul>}
    {met.length > 0 && <details className="an-fold"><summary>{d.met(count ?? met.length)}</summary>
      <ul className="an-promises">{met.map(x => <li key={x.id}><PromiseRow promise={x} /></li>)}</ul></details>}
  </>;
}

function PromiseRow({ promise }: { promise: DocPromise }) {
  return <article className="an-promise" data-promise={promise.id}>
    <p className="an-promise-head"><ResultState value={promise.result} labels={d.results} /> <span className="an-kind">{label(d.kinds, promise.kind)}</span></p>
    <PromisePlaces promise={promise} />
    {promise.note && <p className="an-text">{promise.note}</p>}
    <CommandRefs ids={promise.commands} />
    <ProblemLinks ids={promise.findings} />
  </article>;
}

// Links to problems, each with the item that lists it and, for one that is not open there, why.
export function ProblemLinks({ ids }: { ids: string[] }) {
  const { findings, placeOf, openFinding } = useAnalysis();
  const rows = ids.flatMap(id => findings.get(id) ?? []);
  if (rows.length === 0) return null;
  return <ul className="an-links">{rows.map(f => {
    const place = placeOf(f.id);
    return <li key={f.id}><button type="button" className="linklike" data-open-finding={f.id} onClick={() => openFinding(f.id)}>{f.displayTitle ?? f.title}</button>
      {place && <span className="an-kind">{label(t.items, place.item)}{place.list === 'wrong' || place.list === 'fixed' ? ` · ${t.verdict[place.list]}` : place.list === 'outside' ? ` · ${t.change.outside}` : ''}</span>}</li>;
  })}</ul>;
}
