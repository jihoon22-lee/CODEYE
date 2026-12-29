import { useState, type ReactNode } from 'react';
import { sourceEvidenceURL, type Finding } from '../analysisReport';
import { FindingActions, useLinkedFinding } from '../FindingActions';
import { label } from '../format';
import { FindingHistory, dispositionText, findingBadge } from '../HistoryView';
import { analysisKo as t } from '../locales/analysis-ko';
import { findingActionsKo } from '../locales/finding-actions-ko';
import { codeLabels } from '../locales/codeLabels';
import { ko } from '../locales/ko';
import { reportKo } from '../locales/report-ko';
import { ReportIcon } from '../ReportLayout';
import { IssueBadge, ReportPath, ReportPreview, sourceLocation, type ReportHistory } from '../ReportParts';
import { AssessmentDetail } from './AssessmentDetail';
import { CommandRefs } from './Commands';
import { State, stageTitle, useAnalysis, type Tone } from './context';
import { EarlierNotes, Since } from './Earlier';
import { nothingLookedAt, stageStatus, toolResultsUnread, type DocPromise, type Lines, type LookedAt, type ProblemItem, type StagedAnalysis } from './model';

const p = t.problem;
const VERDICT_TONES: Record<string, Tone> = { reproduced: 'ok', confirmed_by_code: 'ok', unconfirmed: 'muted', wrong: 'muted', fixed: 'ok' };
const VERDICT_ICONS: Record<string, string> = { reproduced: '●', confirmed_by_code: '◐', unconfirmed: '○', wrong: '✕', fixed: '✓' };

// The recheck's answer in words. An improvement of a report from before the improvements were
// rechecked has none.
export function Verdict({ f }: { f: Finding }) {
  if (!f.problem || f.problem.item === 'improvement' && !f.problem.verdict) return null;
  const verdict = f.problem.verdict ?? 'unconfirmed';
  return <State tone={VERDICT_TONES[verdict] ?? 'plain'} icon={VERDICT_ICONS[verdict]} data-verdict={verdict}>{label(t.verdict, verdict)}</State>;
}
// How often a problem happens, in words; nothing in a report from before the stages said so.
export function Occurs({ f }: { f: Finding }) {
  const occurs = f.problem?.occurs;
  return occurs ? <span className="an-kind" data-occurs={occurs}>{label(t.occurs, occurs)}</span> : null;
}
export function Severity({ value }: { value: string }) {
  return <span className={'badge pill sev sev-' + (Object.hasOwn(reportKo.severity, value) ? value : 'unknown')}>{reportKo.severityBadge(label(reportKo.severity, value))}</span>;
}

function lookedText(analysis: StagedAnalysis, l: LookedAt): string {
  const status = stageStatus(analysis, l.stage);
  const stage = stageTitle(l.stage);
  const unit = label(t.units, l.unit);
  if (l.done === 0) {
    if (l.unit === 'tool_results' && l.total === 0 && (status === 'done' || status === 'not_done')) {
      return t.lookedNoOutput(stage, unit, status === 'not_done');
    }
    if (status === 'not_done') {
      if (l.unit === 'tool_results' && l.total > 0) return t.lookedUnread(stage, unit, l.total);
      return t.lookedSkipped(stage);
    }
    if (status === 'not_applicable') return t.lookedEmpty(stage, unit);
    if (l.total === 0) return status === 'done' ? t.lookedEmpty(stage, unit) : t.lookedUnknown(stage, unit);
  }
  return t.looked(stage, unit, l.done, l.total);
}
// What the stages looked at for an item, one entry per stage: a stage that did not run says so.
export function LookedAtList({ looked }: { looked: LookedAt[] }) {
  const { analysis } = useAnalysis();
  if (looked.length === 0) return null;
  return <ul className="an-looked" aria-label={t.first.looked}>{looked.map(l => <li key={l.stage + l.unit} data-looked={l.stage}>
    {lookedText(analysis, l)}
  </li>)}</ul>;
}

export function ItemLead({ text, looked }: { text?: string; looked: LookedAt[] }) {
  return <div className="an-item-lead">
    {text && <p className="an-text">{text}</p>}
    {looked.length > 0 && <div className="an-looked-row"><b>{t.first.looked}</b><LookedAtList looked={looked} /></div>}
  </div>;
}

// What the tools found when no stage read it: the report's counts by area, and where the results
// are. Nothing found is nothing left unread.
export function ToolResults() {
  const { report, openStage } = useAnalysis();
  const areas = report.areas;
  if (!areas || !toolResultsUnread(report.observations) || TOOL_AREAS.every(area => areas[area] === 0)) return null;
  const k = t.toolResults;
  return <section className="an-tool-results">
    <p><b>{k.title}</b> {k.line}</p>
    <dl className="an-counts">{TOOL_AREAS.map(area => <div key={area}><dt>{codeLabels.areas[area]}</dt><dd>{areas[area]}</dd></div>)}</dl>
    <p className="an-tool-links">{(['static_analysis', 'structure'] as const).map(stage =>
      <button key={stage} type="button" className="linklike" onClick={() => openStage(stage)}>{t.first.openStage(stageTitle(stage))}</button>)}</p>
  </section>;
}
const TOOL_AREAS = ['static_analysis', 'structure', 'duplication', 'secrets'] as const;

// The problems of one item: the confirmed ones first, the ones the recheck could not settle below
// them, then folds for the ones that are rare or do not happen now, for what stands outside the
// change of a pull request, for what is fixed since the last analysis, for what the recheck found
// wrong and for what a person's judgement hid.
export function ProblemList({ item, history }: { item: ProblemItem; history?: ReportHistory }) {
  const { analysis, findings } = useAnalysis();
  const r = analysis.results[item];
  const rows = (ids: string[]) => ids.flatMap(id => findings.get(id) ?? []).map(f => <ProblemCard key={f.id} f={f} history={history} />);
  const folded = r.findings.length - r.folded, open = folded - r.unconfirmed;
  return <>
    {r.findings.length === 0 && <p className="an-empty">{r.outside.length > 0 ? p.noneInChange : nothingLookedAt(analysis, r.lookedAt) ? p.notLooked : p.none}</p>}
    {r.findings.length === 0 && item !== 'doc_gap' && <ToolResults />}
    {open > 0 && <section className="an-problems" data-problems="confirmed">
      {r.unconfirmed > 0 && <h6>{p.confirmed}</h6>}
      {rows(r.findings.slice(0, open))}
    </section>}
    {r.unconfirmed > 0 && <section className="an-problems" data-problems="unconfirmed">
      <h6>{p.unconfirmed}</h6>
      {rows(r.findings.slice(open, folded))}
    </section>}
    {r.folded > 0 && <details className="an-fold" data-problems="folded"><summary>{p.folded(r.folded)}</summary>{rows(r.findings.slice(folded))}</details>}
    {r.outside.length > 0 && <details className="an-fold" data-problems="outside"><summary>{p.outside(r.outside.length)}</summary>{rows(r.outside)}</details>}
    {r.fixed.length > 0 && <details className="an-fold" data-problems="fixed"><summary>{p.fixed(r.fixed.length)}</summary>{rows(r.fixed)}</details>}
    {r.wrong.length > 0 && <details className="an-fold" data-problems="wrong"><summary>{p.wrong(r.wrong.length)}</summary>{rows(r.wrong)}</details>}
    {r.hidden.length > 0 && <details className="an-fold" data-problems="hidden"><summary>{p.hidden(r.hidden.length)}</summary>{rows(r.hidden)}</details>}
  </>;
}

export function ProblemCard({ f, history }: { f: Finding; history?: ReportHistory }) {
  const { analysis, checklist: items, statuses, cases } = useAnalysis();
  const row = cases.get(f.id);
  const linked = useLinkedFinding(f.id);
  const [opened, setOpened] = useState(false);
  const comparison = history?.load.state === 'ready' ? history.load.value : null;
  const status = statuses.get(f.id);
  // Compared with the analysis this one went on from, the state would only repeat the mark.
  const told = comparison?.baseline != null && comparison.baseline.runID === analysis.earlier?.run;
  const badge = comparison ? findingBadge(status && told ? { ...status, state: null } : status)
    : f.disposition === 'open' ? null : ko.history.publicationBadge(dispositionText(f.disposition));
  const place = f.places?.[0];
  const checklist = f.problem?.checklist ? items.get(f.problem.checklist) : undefined;
  const fixed = f.problem?.verdict === 'fixed';
  return <div className="card report-card report-finding an-problem" data-linked={linked || undefined}>
    <details data-finding-id={f.id} className="finding-card" onToggle={e => { if (e.currentTarget.open) setOpened(true); }}>
      <summary>
        <strong>{row?.text?.heading ?? f.displayTitle ?? f.title}</strong>
        <span className="an-problem-marks">
          <Severity value={f.severity} />
          <Verdict f={f} />
          {!fixed && <Occurs f={f} />}
          <Since f={f} />
          {linked && <span className="badge pill finding-linked-badge">{findingActionsKo.linked}</span>}
          {badge && <span className="badge pill tone-plain">{badge}</span>}
          <IssueBadge issue={status?.issue} />
          {place ? <span className="where"><ReportPath value={sourceLocation(place.path, place.start, place.end)} /></span> : <span className="an-kind">{checklist?.name ?? p.noCode}</span>}
        </span>
        {fixed && f.problem?.verdictReason && <span className="an-fixed-by">{f.problem.verdictReason}</span>}
      </summary>
      <div className="finding-body">
        {row ? <>
          <AssessmentDetail f={f} row={row}><ProblemBody f={f} opened={opened} original /></AssessmentDetail>
          <ProblemEvidence f={f} />
        </> : <ProblemBody f={f} opened={opened} />}
        <FindingActions f={f} />
        {comparison && status && history && <FindingHistory api={history.api} comparison={comparison} status={status}
          entry={status.entry} onChanged={history.reload} />}
      </div>
    </details>
  </div>;
}

function Row({ name, children }: { name: string; children: ReactNode }) {
  return <div className="an-row"><dt>{name}</dt><dd>{children}</dd></div>;
}

function ProblemBody({ f, opened, original = false }: { f: Finding; opened: boolean; original?: boolean }) {
  const { checklist: items, promises, promiseByFinding, openChecklist } = useAnalysis();
  const x = f.problem;
  const checklist = x?.checklist ? items.get(x.checklist) : undefined;
  // The promise the problem breaks: named by it, or a promise whose comparison names the problem.
  const promise = x?.item === 'doc_gap' ? (x.promise ? promises.get(x.promise) : undefined) ?? promiseByFinding.get(f.id) : undefined;
  const previous = x?.earlier?.state === 'not_checked';
  const conditions = f.conditions.map(c => c.statement).filter(Boolean);
  const checks = f.verification.filter(Boolean);
  return <>
    <dl className="an-rows">
      {conditions.length > 0 && <Row name={p.when}>{conditions.length === 1 ? conditions[0] : <ul>{conditions.map((c, i) => <li key={i}>{c}</li>)}</ul>}</Row>}
      {f.impact && <Row name={p.what}>{f.impact}</Row>}
      {(x?.brokenPromise || x?.userHarm) && <Row name={p.worth}>
        {x.brokenPromise && <p><b>{p.brokenPromise}</b> {x.brokenPromise}</p>}
        {x.userHarm && <p><b>{p.userHarm}</b> {x.userHarm}</p>}
      </Row>}
      {f.recommendation && <Row name={p.fix}>{f.recommendation}</Row>}
      {checks.length > 0 && <Row name={p.verification}>{checks.length === 1 ? checks[0] : <ul>{checks.map((c, i) => <li key={i}>{c}</li>)}</ul>}</Row>}
      {x?.earlier && <Row name={t.earlier.since}><EarlierNotes f={f} x={x} opened={opened} /></Row>}
      {(x?.verdictReason || x?.recordedSeverity || x?.recordedItem) && <Row name={previous ? t.earlier.reason : p.recheck}>
        {x.verdictReason && <p><Verdict f={f} /> {x.verdictReason}</p>}
        {x.recordedSeverity && <p>{p.severityChanged(label(reportKo.severity, x.recordedSeverity), label(reportKo.severity, f.severity))}</p>}
        {x.recordedItem && <p>{p.movedHere(label(t.items, x.recordedItem))}</p>}
      </Row>}
      {checklist && <Row name={p.checklist}><button type="button" className="linklike" onClick={() => openChecklist(checklist.id)}>{checklist.name}</button></Row>}
    </dl>
    {promise && <PromisePlaces promise={promise} />}
    {!original && <ProblemEvidence f={f} />}
    {x && <p className="an-found-in">{p.foundIn([x.stage, ...(x.alsoRecorded ?? [])].map(stageTitle).join(' · '))}</p>}
  </>;
}

// The evidence of a problem: the code or document lines, then the commands whose result shows it. Of
// a fixed one it is what the recheck named; where it named no lines, those where the problem stood.
function ProblemEvidence({ f }: { f: Finding }) {
  const fixed = f.problem?.verdict === 'fixed';
  const lines = f.evidence.filter(e => e.path && e.lines);
  const named = fixed ? lines.filter(e => f.counter.includes(e.id)) : [];
  const cited = named.length > 0 ? named : lines;
  const lead = cited.find(e => e.kind === 'code' && e.excerpt);
  const commands = [...new Set([...(f.problem?.commands ?? []), ...f.evidence.flatMap(e => e.command ?? [])])];
  if (cited.length === 0 && commands.length === 0) return null;
  return <section className="an-evidence">
    <h6>{fixed ? p.fixedEvidence : p.evidence}</h6>
    {lead?.excerpt && lead.path && lead.lines && <ReportPreview path={lead.path} start={lead.lines.start} end={lead.lines.end} excerpt={lead.excerpt} title={f.displayTitle ?? f.title} />}
    {cited.length > 0 && <ul className="an-evidence-places">{cited.map(e => <li key={e.id}><Place at={{ path: e.path!, ...e.lines! }} /></li>)}</ul>}
    {commands.length > 0 && <div className="an-evidence-commands"><b>{p.commands}</b><CommandRefs ids={commands} /></div>}
  </section>;
}

// A place in the source, always with its path and lines; a link where the source can be opened.
export function Place({ at }: { at: Lines }) {
  const { report } = useAnalysis();
  const place = <ReportPath value={sourceLocation(at.path, at.start, at.end)} />;
  const href = sourceEvidenceURL(report.sourceBase, at.path, at.start, at.end);
  return href ? <a className="an-place" href={href} target="_blank" rel="noopener noreferrer">{place}<ReportIcon name="external" /></a> : place;
}

// A promise of the documents beside the code that carries it out.
export function PromisePlaces({ promise }: { promise: DocPromise }) {
  const d = t.promise;
  return <div className="an-pair">
    <div><b>{d.document}</b><p className="an-text">{promise.text}</p><Place at={promise.location} /></div>
    <div><b>{d.code}</b>
      {promise.locations.length > 0 ? <ul className="an-places">{promise.locations.map(l => <li key={sourceLocation(l.path, l.start, l.end)}><Place at={l} /></li>)}</ul>
        : <p className="an-text">{d.noCode}</p>}
      {promise.searched && <p className="small">{d.searched}: {promise.searched}</p>}
    </div>
  </div>;
}
