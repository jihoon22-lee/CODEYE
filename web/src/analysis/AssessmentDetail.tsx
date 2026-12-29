import type { ReactNode } from 'react';
import type { Finding } from '../analysisReport';
import { label } from '../format';
import { assessmentKo as k } from '../locales/assessment-ko';
import { CommandRefs } from './Commands';
import { useAnalysis } from './context';
import { followUp, supportsReproduction, type AssessmentCase, type CaseTrial } from './model';

function Pair({ title, children, difference = false }: { title: string; children?: ReactNode; difference?: boolean }) {
  if (!children) return null;
  return <div data-difference={difference || undefined}><dt>{title}</dt><dd>{children}</dd></div>;
}

function Trial({ trial: q, finding }: { trial: CaseTrial; finding: Finding }) {
  const { report } = useAnalysis();
  const measured = Boolean(q.experiment && q.normal);
  const failedControl = report.includesCode && measured && q.controlExpected !== q.controlActual;
  const result = !measured ? k.untested : !report.includesCode ? k.omitted
    : failedControl ? k.controlMismatch
    : q.expected === q.actual ? k.matched
    : supportsReproduction(finding, q, true) ? k.proved : k.observation;
  return <div className="assessment-trial">
    <dl>
      <Pair title={k.trialResult} difference={failedControl}>{result}</Pair>
      <Pair title={k.trigger}>{q.condition}</Pair>
      <Pair title={k.expected}>{q.expected}</Pair>
      <Pair title={k.actual} difference={report.includesCode && measured && q.expected !== q.actual}>{q.actual ?? k.untested}</Pair>
      <Pair title={k.control}>{q.control}</Pair>
      <Pair title={k.expectedControl}>{q.controlExpected}</Pair>
      <Pair title={k.observed} difference={failedControl}>{q.controlActual ?? k.untested}</Pair>
    </dl>
    {q.normal && q.experiment && <CommandRefs ids={[q.experiment, q.normal]} />}
  </div>;
}

export function AssessmentDetail({ f, row, children }: { f: Finding; row: AssessmentCase; children: ReactNode }) {
  const { backToSummary, report, counterparts, findings, openFinding } = useAnalysis();
  const other = findings.get(counterparts.get(f.id) ?? '');
  const n = row.text;
  const pending = f.problem?.item !== 'improvement' && !['confirmed_by_code', 'reproduced'].includes(f.problem?.verdict ?? '');
  const impact = n?.impact ?? f.impact;
  const verify = n?.verify ?? f.verification.join(' ');
  const action = n?.action ?? f.recommendation;
  const actual = f.problem?.verdictReason;
  return <div className="assessment-case">
    {impact && <p className="assessment-impact">{pending && <b>{k.possibleImpact} </b>}{impact}</p>}
    {other && <section className="assessment-related">
      <h6>{row.relatedFinding ? k.relatedObservation : k.relatedQuestion}</h6>
      <button type="button" className="linklike" onClick={() => openFinding(other.id)}>{other.title} <span aria-hidden="true">→</span></button>
    </section>}
    {row.trials.length === 0 && <div className="assessment-trial">
      <dl>
        <Pair title={k.trigger}>{f.conditions.map(c => c.statement).join(' ')}</Pair>
        <Pair title={k.expected}>{f.problem?.brokenPromise}</Pair>
        <Pair title={pending ? k.remaining : k.why}>{actual}</Pair>
      </dl>
    </div>}
    {row.trials.map((q, i) => <Trial key={i} trial={q} finding={f} />)}
    {n && <section><h6>{k.cause}</h6><p>{n.cause}</p></section>}
    {row.trials.length > 0 && actual && <section><h6>{pending ? k.remaining : k.why}</h6><p className="assessment-reason">{actual}</p></section>}
    {row.dissent.length > 0 && <section><h6>{k.dissent}</h6><ul className="assessment-dissent">
      {row.dissent.map((o, i) => <li key={i}><b>{label(k.statuses, o.result)}</b> {o.note}</li>)}
    </ul></section>}
    {pending && <section><h6>{k.check}</h6><p>{k[followUp(row, report.includesCode === true)]}</p></section>}
    {action && <section><h6>{pending ? k.ifConfirmed : k.remedy}</h6><p>{action}</p></section>}
    {verify && <section><h6>{k.verify}</h6><p>{verify}</p></section>}
    <details className="assessment-original"><summary>{k.original}</summary>
      {n && f.title !== n.heading && <p><b>{k.originalName}</b> {f.title}</p>}
      {children}
    </details>
    {backToSummary && <button className="linklike assessment-return" type="button" onClick={() => backToSummary(f.id)}>← {k.back}</button>}
  </div>;
}
