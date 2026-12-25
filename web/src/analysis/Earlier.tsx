import { useEffect, useState } from 'react';
import type { Finding } from '../analysisReport';
import { ApiError } from '../api';
import { useFindingHref } from '../FindingActions';
import { formatInstant, label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { ReportPath } from '../ReportParts';
import { State, useAnalysis } from './context';
import { judgedEarlier, type Problem } from './model';

// What the screen says of the problems an earlier analysis found (docs/REPORT.md#carried-problems).
// The report of an analysis that went on from none has nothing of this.
const e = t.earlier;

// The line under the overview: how many of the problems are new, went on and are fixed.
export function EarlierLine() {
  const last = useAnalysis().analysis.earlier;
  if (!last) return null;
  const states = [['kept', last.kept], ['confirmed', last.confirmed], ['not_checked', last.notChecked]] as const;
  const parts = states.filter(([, n]) => n > 0).map(([state, n]) => `${e.states[state]} ${n}`).join(', ');
  return <p className="an-earlier">{e.lead(formatInstant(last.finished).slice(0, 16))} <span>{e.states.new} <b>{last.new}</b></span>
    {' · '}<span>{e.states.carried} <b>{last.kept + last.confirmed + last.notChecked}</b>{parts && `(${parts})`}</span>
    {' · '}<span>{e.states.fixed} <b>{last.fixed}</b></span></p>;
}

// What became of a problem, in the word of the lists. One a person had put aside is not argued again
// though its code changed; one that was argued again can still be unsettled.
function wordOf(x: Problem): string {
  const { state, changed } = x.earlier!;
  if (state === 'kept' && changed) return 'aside';
  return state === 'confirmed' && x.verdict === 'unconfirmed' ? 'unsettled' : state;
}
function saidOf(x: Problem): string {
  const word = wordOf(x);
  if (word === 'confirmed' && x.verdict === 'wrong') return 'wrong';
  return word === 'not_checked' && x.earlier!.changed ? 'changed' : word;
}

// Whether a problem is new or went on, beside its other marks: when it was found first and what
// became of it. The mark of a fixed one already says what became of it.
export function Since({ f }: { f: Finding }) {
  const { analysis } = useAnalysis();
  const x = f.problem;
  if (!analysis.earlier || !x) return null;
  if (!x.earlier) return <State tone="info" icon="＋" data-since="new">{e.states.new}</State>;
  const found = e.found(formatInstant(x.earlier.foundAt).slice(0, 10));
  return <span className="an-kind" data-since={x.earlier.state}>
    {x.earlier.state === 'fixed' ? found : [e.states.carried, label(e.states, wordOf(x)), found].join(' · ')}</span>;
}

// What became of the problem, when it was found first and, where this analysis did not argue it
// again, the way to the report its verdict is of. opened: the reader opened the problem.
export function EarlierNotes({ f, x, opened }: { f: Finding; x: Problem; opened: boolean }) {
  const { foundAt, evidenceRun, commands, gone } = x.earlier!;
  const { analysis } = useAnalysis();
  const uncertain = x.earlier!.state === 'not_checked' || x.verdict === 'unconfirmed';
  const current = x.earlier!.state === 'not_checked' ? analysis.stages.find(s => s.id === 'recheck') : undefined;
  const elsewhere = judgedEarlier(x) || uncertain;
  const removed = useReportGone(evidenceRun, elsewhere && opened);
  const href = useFindingHref()?.(f.id, evidenceRun);
  return <>
    <p>{label(e.said, saidOf(x))}</p>
    <p><b>{e.foundAt}</b> {formatInstant(foundAt)}</p>
    {elsewhere && (commands.length > 0 || href || removed) && <p><b>{e.basis}</b> {commands.length > 0 && <>{e.commands(commands)} </>}
      {removed ? e.removed : href && <a href={href}>{e.open}</a>}</p>}
    {current?.reason && <p><b>{t.problem.recheck}</b> {current.reason}</p>}
    {uncertain && <p><b>{e.remaining}</b> {e.uncertain}</p>}
    {gone.length > 0 && <p><b>{e.gone}</b> {gone.map((at, i) => <span key={at}>{i > 0 && ', '}<ReportPath value={at} /></span>)}</p>}
  </>;
}

// The reports of a project go together, but one can be missing. It is asked for when the first
// problem that rests on it is opened; only an answer that it is not there takes the link away.
function useReportGone(run: string, ask: boolean): boolean {
  const { api, goneReports: asked } = useAnalysis();
  const [gone, setGone] = useState(false);
  useEffect(() => {
    if (!api || !ask) return;
    let current = true;
    let answer = asked.get(run);
    if (!answer) asked.set(run, answer = api.getRun(run).then(r => r.reportRevision === undefined, (err: unknown) => err instanceof ApiError && err.status === 404));
    void answer.then(value => { if (current) setGone(value); });
    return () => { current = false; };
  }, [api, asked, run, ask]);
  return gone;
}
