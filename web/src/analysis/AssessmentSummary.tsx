import { useMemo, useState, type ReactNode } from 'react';
import { phaseRecords, type PhaseKey } from '../analysisPhases';
import { label } from '../format';
import type { Comparison } from '../comparison';
import { ko } from '../locales/ko';
import { findingBadge, stateText } from '../HistoryView';
import { analysisKo as t } from '../locales/analysis-ko';
import { assessmentKo as k } from '../locales/assessment-ko';
import { analysisStagesKo } from '../locales/analysis-stages-ko';
import { ReportIcon } from '../ReportLayout';
import { GapResults } from '../ReportSections';
import { StageState, stageTitle, useAnalysis } from './context';
import { EarlierLine } from './Earlier';
import { followUp, pendingCount, PROBLEM_ITEMS, supportsReproduction } from './model';
import { ReasonLines } from './NotDone';
import { Place, Severity, Verdict } from './Problems';
import { ResultCards } from './ResultCards';
import './assessment.css';

// The same case and links are used on both sides of the summary/detail switch.
function Action({ id, pending = false }: { id: string; pending?: boolean }) {
  const { findings, cases, openFinding, statuses, report } = useAnalysis();
  const f = findings.get(id)!, row = cases.get(id)!;
  const n = row.text;
  const anchor = n ? f.evidence.find(e => e.id === n.evidence) : undefined;
  const location = anchor?.path && anchor.lines ? { path: anchor.path, ...anchor.lines } : f.places?.[0];
  const trial = report.includesCode ? row.trials.find(q => supportsReproduction(f, q, true)) : undefined;
  const title = n?.heading ?? f.title;
  const condition = trial?.condition ?? f.conditions[0]?.statement;
  const proof = trial?.actual ?? n?.cause;
  const action = pending ? k[followUp(row, report.includesCode === true)] : n?.action ?? f.recommendation;
  const impact = n?.impact ?? f.impact;
  const state = findingBadge(statuses.get(f.id));
  return <article className="assessment-action" data-summary-id={id}>
    <div className="assessment-marks"><span className="assessment-topic">{n?.topic ?? label(t.items, f.problem!.item)}</span>
      <Severity value={f.severity} /><Verdict f={f} />{state && <span>{k.current} · {state}</span>}</div>
    <h4>{title}</h4>
    {impact && <p>{pending && <b>{k.possibleImpact} </b>}{impact}</p>}
    {(condition || proof) && <blockquote>
      {condition && condition !== proof && <span>{condition} </span>}{proof}
    </blockquote>}
    {action && <p className="assessment-action-line"><b>{pending ? k.check : k.actions}</b> {action}</p>}
    <footer>
      {location && <div className="assessment-anchor"><Place at={location} /></div>}
      <button type="button" className="linklike assessment-jump" onClick={() => openFinding(id)}>
        {trial && f.problem?.verdict === 'reproduced' ? k.trialDetails : k.details}<span className="visually-hidden"> · {title}</span><span aria-hidden="true"> →</span>
      </button>
    </footer>
  </article>;
}

function Group({ title, rows, pending }: { title: string; rows: string[]; pending?: boolean }) {
  if (rows.length === 0) return null;
  return <section className="assessment-group">
    <h3>{title} <small>{k.count(rows.length)}</small></h3>
    <div className="assessment-grid">{rows.map(id => <Action key={id} id={id} pending={pending} />)}</div>
  </section>;
}

// A lead can cite a confirmed issue that is folded because it is rare.
// Link to its evidence without changing the priority list or case count.
function LeadReferences({ ids }: { ids: string[] }) {
  const { findings, cases, openFinding } = useAnalysis();
  if (!ids.length) return null;
  return <nav className="assessment-sources" aria-label={k.leadSources}>
    <strong>{k.leadSources}</strong>
    <ul>{ids.map(id => <li key={id}>
      <button type="button" className="linklike assessment-jump" data-lead-finding={id} onClick={() => openFinding(id, 'lead')}>
        {cases.get(id)?.text?.heading ?? findings.get(id)!.title}<span aria-hidden="true"> →</span>
      </button>
    </li>)}</ul>
  </nav>;
}

// Keep both destinations and their verdicts. Only adjacent entries in
// the same visible section can share a heading without reordering it.
function RelatedRows({ ids }: { ids: [string, string] }) {
  const { findings, cases, openFinding } = useAnalysis();
  const observed = cases.get(ids[0])!.relatedFinding ? ids[1] : ids[0];
  return <li className="assessment-pair">
    <strong>{cases.get(observed)?.text?.heading ?? findings.get(observed)!.title}</strong>
    {ids.map(id => {
      const f = findings.get(id)!;
      const text = id === observed ? k.relatedObservation : k.relatedQuestion;
      return <div key={id} data-summary-id={id}>
        <button type="button" className="linklike assessment-jump" aria-label={k.relatedLabel(text, f.title)}
          onClick={() => openFinding(id)}>{text}<span aria-hidden="true"> →</span></button>
        <span className="assessment-marks"><Severity value={f.severity} /><Verdict f={f} /></span>
      </div>;
    })}
  </li>;
}

function Other({ ids, rare }: { ids: string[]; rare?: boolean }) {
  const { findings, cases, openFinding, counterparts } = useAnalysis();
  if (ids.length === 0) return null;
  return <details className="assessment-more" open={!rare}>
    <summary>{rare ? k.hidden(ids.length) : k.moreIssues(ids.length)}</summary>
    <ul>{ids.map((id, index) => {
      const pair = counterparts.get(id);
      if (pair && pair === ids[index - 1]) return null;
      if (pair && pair === ids[index + 1]) return <RelatedRows key={id} ids={[id, pair]} />;
      const f = findings.get(id)!;
      return <li key={id} data-summary-id={id}><button type="button" className="linklike assessment-jump" onClick={() => openFinding(id)}>
        {cases.get(id)?.text?.heading ?? f.title}
      </button><span className="assessment-marks"><Severity value={f.severity} /><Verdict f={f} /></span></li>;
    })}</ul>
  </details>;
}

function Scope() {
  const { analysis, openItem, openStage, openChecklist } = useAnalysis();
  const { not_done: limits } = analysis.results;
  const verified = analysis.checklist.filter(c => c.level === 'works');
  const phases = analysis.assessment!.phases;
  const statuses = new Map(analysis.stages.map(s => [s.id, s.status]));
  const destination = (key: PhaseKey) => {
    const stages = phaseRecords[key];
    return stages.find(id => ['partial', 'not_done'].includes(statuses.get(id) ?? '')) ?? stages[0];
  };
  return <>
    {limits.parts.length > 0 && <section className="assessment-group assessment-limits">
      <h3>{k.limitations} <small>{k.count(limits.count)}</small></h3>
      <ul>{limits.parts.filter(p => p.kind === 'stage' || p.kind === 'blocker').map((p, i) =>
        <li key={i}><b>{p.title ?? stageTitle(p.stage)}</b><ReasonLines reason={p.reason} unblock={p.unblock} /></li>)}</ul>
      <button className="linklike" type="button" onClick={() => openItem('not_done')}>{k.goLimits} →</button>
    </section>}
    <section className="assessment-group">
      <h3>{k.coverage}</h3>
      {verified.length > 0 && <details className="assessment-more">
        <summary>{k.normal} · {k.checks(verified.length)}</summary>
        <ul>{verified.map(c => <li key={c.id}><button className="linklike" type="button" onClick={() => openChecklist(c.id)}>{c.name}</button></li>)}</ul>
      </details>}
      <ResultCards />
      {analysis.results.implementation.broken > 0 && <p>{k.checkReason}</p>}
    </section>
    <section className="assessment-group">
      <h3>{k.phases}</h3>
      <ol className="assessment-phases">{phases.map(p => <li key={p.id}><button type="button" onClick={() => openStage(destination(p.id))}>
        <strong>{analysisStagesKo.phases[p.id]}</strong><StageState status={p.status} /><ReportIcon name="jump" />
      </button></li>)}</ol>
    </section>
  </>;
}

// Make long editorial text easier to scan without rewriting or dropping a
// character. Keep authored line breaks and never split a single sentence.
function overviewParagraphs(text: string) {
  const measure = 180;
  if (text.length <= measure || /[\r\n]/.test(text) || typeof Intl.Segmenter !== 'function') return [text];
  const target = text.length / Math.ceil(text.length / measure);
  const blocks: string[] = [];
  let start = 0;
  for (const { index, segment } of new Intl.Segmenter('ko-KR', { granularity: 'sentence' }).segment(text)) {
    // Break at the nearer sentence boundary, leaving room for a final paragraph.
    if (index > start && index - start + segment.length / 2 > target && text.length - index >= target / 2) {
      blocks.push(text.slice(start, index));
      start = index;
    }
  }
  blocks.push(text.slice(start));
  return blocks;
}

export function AssessmentSummary({ change, compare, baseline }: { change?: ReactNode; compare?: () => void; baseline?: Comparison }) {
  const { analysis, findings, report } = useAnalysis();
  const x = analysis.assessment!;
  const comparison = baseline?.baseline && baseline.comparable && baseline.compared === 'all_results' ? baseline : null;
  const selected = new Set([...x.actions, ...x.investigate]);
  const rare = new Set(PROBLEM_ITEMS.flatMap(key => {
    const group = analysis.results[key];
    return group.findings.slice(group.count - group.folded);
  }));
  const others = x.cases.map(c => c.finding).filter(id => !selected.has(id));
  const cited = new Set(x.sources);
  const references = x.heading ? others.filter(id => rare.has(id) && cited.has(id)) : [];
  const proof = x.cases.filter(c => c.trials.some(q => supportsReproduction(findings.get(c.finding)!, q, report.includesCode === true)));
  const [showGaps, setShowGaps] = useState(false);
  const pending = PROBLEM_ITEMS.reduce((n, item) => n + pendingCount(analysis.results[item], findings), 0);
  const gaps = report.areas?.gaps ?? 0;
  const incomplete = analysis.results.not_done.count > 0 || pending > 0 || gaps > 0;
  const state = x.actions.length ? k.needsAction : incomplete ? k.needsReview : x.cases.length ? k.improve : k.read;
  const title = x.heading ?? (x.actions.length ? findings.get(x.actions[0]!)?.title : incomplete ? k.noDecision : k.noAction);
  const overview = report.includesCode ? analysis.overview : undefined;
  const paragraphs = useMemo(() => overview ? overviewParagraphs(overview) : [], [overview]);
  return <div className="assessment-summary">
    <section className="assessment-hero">
      <span>{k.lead}　·　{state}</span>
      <h2>{title}</h2>
      <div className="assessment-tally"><span>{k.total(x.cases.length, rare.size)}</span>
        {pending > 0 && <span>{k.pending(pending)}</span>}
        {proof.length > 0 && <span>{k.proof(proof.length)}</span>}</div>
      {x.editing !== 'complete' && <p className="assessment-fallback">{k.fallback}</p>}
      {paragraphs.map((text, i) => <p key={i}>{text}</p>)}
      <LeadReferences ids={references} />
    </section>
    {gaps > 0 && report.sections && <details className="assessment-more assessment-gaps" onToggle={e => setShowGaps(e.currentTarget.open)}>
      <summary>{k.gaps(gaps)}</summary>
      {showGaps && <GapResults report={report} sections={report.sections} />}
    </details>}
    {change}
    <Group title={k.first} rows={x.actions} />
    <Group title={k.uncertain} rows={x.investigate} pending />
    {others.length > 0 && <section className="assessment-group">
      <h3>{k.more}</h3>
      <Other ids={others.filter(id => !rare.has(id))} />
      <Other ids={others.filter(id => rare.has(id))} rare />
    </section>}
    {(analysis.earlier || comparison) && <section className="assessment-group assessment-changes">
      <h3>{k.changes}</h3><EarlierLine />
      {comparison && <dl aria-label={ko.history.counts} className="assessment-delta">
        {Object.keys(ko.history.states).map(key => <div key={key}><dt>{stateText(key)}</dt><dd>{k.count(comparison.counts[key] ?? 0)}</dd></div>)}
      </dl>}
      {compare && <button type="button" className="linklike" onClick={compare}>{k.previous} →</button>}
    </section>}
    <Scope />
  </div>;
}
