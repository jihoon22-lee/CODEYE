import type { ReactNode } from 'react';
import { diagnosticDescription, reportKo } from '../locales/report-ko';
import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { codeText } from '../locales/codeLabels';
import type { ReportHistory } from '../ReportParts';
import { ReportIcon } from '../ReportLayout';
import { MeasuredResults, SecretResults, StaticToolResults, Table, TestRunOverview } from '../ReportSections';
import { CommandList, CommandRefs, SavedScreen, duration } from './Commands';
import { ResultState, StageState, State, useAnalysis } from './context';
import { AppLine, ReviewLine, TestLine } from './Implementation';
import { Since } from './Earlier';
import { judgedEarlier, type AnalysisStage, type ResultItem, type StageID } from './model';
import { ReasonLines } from './NotDone';
import { Occurs, Place, Verdict } from './Problems';
import { ProblemLinks } from './Promises';
import { RecordTable } from './Records';
import { phaseKeys, recordedPhase } from '../analysisPhases';
import { analysisStagesKo } from '../locales/analysis-stages-ko';
import { toolSections } from './toolSections';

const s = t.stage;
const NEEDS_REASON = new Set(['partial', 'not_done', 'not_applicable']);

// Why a stage was not done and what to do about it, or, for one that was done without a
// conversation, what it went on from: the report gives that as a code.
function whyOf(x: AnalysisStage): { reason?: string; unblock?: string } | null {
  if (NEEDS_REASON.has(x.status)) return x.reason || x.unblock ? { reason: x.reason, unblock: x.unblock } : null;
  const reason = x.condition && codeText(x.condition);
  return reason ? { reason } : null;
}

// The thirteen stages at a glance, in order: what was done and, for what was not, why and what to do
// about it. A stage opens its record. A reason the stage before already gave is not repeated.
export function StageIndex() {
  const { analysis, openStage } = useAnalysis();
  const statuses = new Map<string, string>(analysis.stages.filter(x => x.recorded).map(x => [x.id, x.status]));
  return <>
    <ol className="plain phase-index" aria-label={analysisStagesKo.phaseList}>
      {phaseKeys.map(key => {
        const status = recordedPhase(id => statuses.get(id), key);
        return <li key={key}><span>{analysisStagesKo.phases[key]}</span>
          {status ? <StageState status={status} /> : analysisStagesKo.resultUnknown}</li>;
      })}
    </ol>
    <ol className="an-stage-index">{analysis.stages.map((x, i) => {
    const before = analysis.stages[i - 1], why = whyOf(x), last = before && whyOf(before);
    const same = why && last && before.status === x.status && last.reason === why.reason && last.unblock === why.unblock;
    return <li key={x.id} data-stage={x.id} data-stage-status={x.status}>
      <button type="button" onClick={() => openStage(x.id)}>
        <span className="an-stage-number">{x.order}</span><span className="an-stage-name">{x.title}</span><StageState status={x.status} /><ReportIcon name="chevron" />
      </button>
      {why && (same ? <p className="an-same-reason">{t.first.sameReason}</p> : <ReasonLines {...why} />)}
    </li>;
  })}</ol></>;
}

export function StageRecords({ open, toggle, history, reveal }: { open: ReadonlySet<StageID>; toggle: (id: StageID) => void; history?: ReportHistory; reveal?: { id: string } }) {
  const { analysis } = useAnalysis();
  return <ol className="an-stages">{analysis.stages.map(x => {
    const shown = open.has(x.id), why = whyOf(x);
    const body = `analysis-stage-${x.id}-record`;
    return <li key={x.id} data-stage={x.id} data-stage-status={x.status}>
      <h6><button type="button" id={`analysis-stage-${x.id}`} aria-expanded={shown} aria-controls={shown ? body : undefined} onClick={() => toggle(x.id)}>
        <ReportIcon name="chevron" /><span className="an-stage-number">{x.order}</span><span className="an-stage-name">{x.title}</span><StageState status={x.status} />
        <span className="an-stage-counts">{countsLine(x)}</span>
      </button></h6>
      {why && <ReasonLines {...why} />}
      {shown && <div id={body} className="an-stage-body" role="region" aria-labelledby={`analysis-stage-${x.id}`}><StageBody stage={x} history={history} reveal={reveal} /></div>}
    </li>;
  })}</ol>;
}

// The work of a stage in numbers, as the report counted it; what a stage does not do is left out.
function countsLine(x: AnalysisStage): string {
  const parts = (Object.keys(s.counts) as (keyof AnalysisStage['counts'])[]).filter(k => k !== 'conversations' && k !== 'records' && x.counts[k] > 0)
    .map(k => `${s.counts[k]} ${x.counts[k]}`);
  const took = x.started && x.ended ? duration(x.started, x.ended) : '';
  return [took, ...parts].filter(Boolean).join(' · ');
}

function ItemButton({ item }: { item: ResultItem }) {
  const { openItem } = useAnalysis();
  return <p><button type="button" className="linklike" onClick={() => openItem(item)}>{s.openItem(t.items[item]!)}</button></p>;
}
function Part({ title, children }: { title: string; children: ReactNode }) {
  return <section><h6>{title}</h6>{children}</section>;
}

function StageBody({ stage, history, reveal }: { stage: AnalysisStage; history?: ReportHistory; reveal?: { id: string } }) {
  const { analysis } = useAnalysis();
  const commands = analysis.commands.filter(c => c.stage === stage.id);
  const screens = commands.filter(c => c.screen);
  const own = OWN[stage.id];
  const lists = Object.entries(stage.records).filter(([name, rows]) => rows.length > 0 && !(own?.records ?? []).includes(name));
  const Own = own?.Body;
  const nothing = !Own && lists.length === 0 && commands.length === 0;
  return <>
    {nothing && <p className="an-empty">{s.empty}</p>}
    {Own && own.first && <Own stage={stage} history={history} reveal={reveal} />}
    {lists.map(([name, rows]) => <RecordTable key={name} name={name} rows={rows} />)}
    {Own && !own.first && <Own stage={stage} history={history} reveal={reveal} />}
    {screens.length > 0 && <Part title={s.screens}><div className="an-screens">{screens.map(c => <SavedScreen key={c.id} file={c.screen!} alt={c.purpose ?? c.command} />)}</div></Part>}
    {commands.length > 0 && <details className="an-fold" data-stage-commands={stage.id}><summary>{s.allCommands(stage.counts.commands)}</summary><CommandList commands={commands} /></details>}
    {stage.models.length > 0 && <p className="an-stage-models">{s.models(stage.models.map(m => m.effort ? `${m.model} (${m.effort})` : m.model))}</p>}
  </>;
}

// What a stage left that the report keeps outside its records, and the records it shows itself.
type OwnProps = { stage: AnalysisStage; history?: ReportHistory; reveal?: { id: string } };
type Own = { Body: (props: OwnProps) => ReactNode; first?: boolean; records?: string[] };
const OWN: Partial<Record<StageID, Own>> = {
  documents: { Body: () => <ItemButton item="doc_gap" /> },
  build: { Body: Recipes, first: true },
  static_analysis: { Body: ToolReading, records: ['judgements'] },
  structure: { Body: Measured },
  checklist: { Body: ChecklistTable, first: true },
  test: { Body: TestTable },
  code_review: { Body: ReviewTable },
  conformance: { Body: PromiseTable },
  app: { Body: AppTable },
  recheck: { Body: VerdictTable },
  summary: { Body: () => <Priorities /> },
};

function Recipes(): ReactNode {
  const { analysis } = useAnalysis();
  if (analysis.recipes.length === 0) return null;
  return <Part title={s.recipes}><div className="an-recipes">{analysis.recipes.map(r => <article key={r.component} className="an-recipe">
    <b>{r.component}</b>
    <dl>{r.steps.map(x => <div key={x.name}><dt>{t.recipe[x.name]}</dt><dd><code>{x.text}</code></dd></div>)}
      {r.settings.length > 0 && <div><dt>{t.recipe.settings}</dt><dd>{r.settings.map(x => <code key={x}>{x}</code>)}</dd></div>}
      {r.services.length > 0 && <div><dt>{t.recipe.services}</dt><dd>{r.services.map(x => <code key={x}>{x}</code>)}</dd></div>}
    </dl>
    <CommandRefs ids={r.commands} />
  </article>)}</div></Part>;
}

// The stage's reading of each tool result, then the tool results themselves.
function ToolReading({ stage, history, reveal }: OwnProps): ReactNode {
  const { report, openItem } = useAnalysis();
  if (!report.sections) return null;
  const sections = toolSections(report.sections);
  const byID = new Map(report.observations.map(o => [o.id, o]));
  const judged = report.observations.filter(o => o.judgement);
  const gapTasks = new Set(sections.gaps.flatMap(g => g.subject ? [JSON.stringify([g.subject, g.detail])] : []));
  return <>
    {judged.length > 0 ? <Part title={s.judged}><Table head={[t.fields.verdict!, t.fields.location!, s.tool, t.fields.reason!, t.fields.problem_id!]} rows={judged.map(o => [
      <State key="v" tone={o.judgement!.verdict === 'fix' ? 'warn' : 'muted'}>{label(t.values.verdict!, o.judgement!.verdict)}</State>,
      o.location ? <Place at={o.location} /> : '—',
      <>{diagnosticDescription(o.tool ?? '', o.rule, o.message) ?? o.message ?? ''} <code>{o.rule}</code></>,
      o.judgement!.reason,
      o.judgement!.finding ? <ProblemLinks ids={[o.judgement!.finding]} /> : '—',
    ])} /></Part> : <RecordTable name="judgements" rows={stage.records.judgements ?? []} />}
    <details className="an-fold" open={reveal ? true : undefined} data-tool-results><summary>{s.tools}</summary>
      <StaticToolResults report={report} sections={sections} byID={byID} gapTasks={gapTasks} openGap={() => openItem('not_done')} history={history} reveal={reveal} /></details>
    <details className="an-fold"><summary>{s.secrets}</summary><SecretResults report={report} sections={sections} byID={byID} /></details>
  </>;
}

function Measured(): ReactNode {
  const { report, openItem } = useAnalysis();
  if (!report.sections) return null;
  const sections = toolSections(report.sections);
  return <details className="an-fold"><summary>{s.measured}</summary>
    <MeasuredResults report={report} sections={sections} byID={new Map(report.observations.map(o => [o.id, o]))} gapTasks={new Set()} openGap={() => openItem('not_done')} />
  </details>;
}

const m = t.implementation;
function ChecklistTable(): ReactNode {
  const { analysis } = useAnalysis();
  if (analysis.checklist.length === 0) return null;
  return <Part title={s.checklist}><Table head={[m.item, t.fields.kind!, m.howToCheck, t.fields.location!]}
    rows={analysis.checklist.map(c => [c.name, label(m.kinds, c.kind), c.howToCheck, <Place key="p" at={c.location} />])} /></Part>;
}
// The project's own tests as the platform ran them, which the stage starts from, then the test of each item.
function TestTable(): ReactNode {
  const { analysis, report } = useAnalysis();
  const rows = analysis.checklist.filter(c => c.test.result !== 'not_tried');
  const ran = report.testResults;
  return <>
    {ran && ran.tasks.length > 0 && <Part title={s.toolTests}><TestRunOverview results={ran} id="analysis-tool-tests" /></Part>}
    {rows.length > 0 && <Part title={s.checks}><Table head={[m.item, m.test]} rows={rows.map(c => [c.name, <TestLine key="t" c={c} />])} /><ItemButton item="implementation" /></Part>}
  </>;
}
function ReviewTable(): ReactNode {
  const { analysis } = useAnalysis();
  const rows = analysis.checklist.filter(c => c.errors.result !== 'not_tried' || c.security.result !== 'not_tried');
  if (rows.length === 0) return null;
  return <Part title={s.checks}><Table head={[m.item, t.fields.result!, m.read, m.problems]} rows={rows.map(c => [c.name,
    <div key="r"><ReviewLine name={m.errors} check={c.errors} /><ReviewLine name={m.security} check={c.security} /></div>,
    <span key="f">{[...new Set([...c.errors.files, ...c.security.files])].map(f => <code key={f} className="an-file">{f}</code>)}</span>,
    c.findings.length > 0 ? <ProblemLinks key="p" ids={c.findings} /> : '—'])} /></Part>;
}
function PromiseTable(): ReactNode {
  const { analysis } = useAnalysis();
  const rows = analysis.promises.filter(p => p.result !== 'not_tried');
  if (rows.length === 0) return null;
  return <Part title={s.promises}><Table head={[t.promise.document, t.fields.result!, t.fields.note!, m.problems]} rows={rows.map(p => [p.text,
    <ResultState key="r" value={p.result} labels={t.promise.results} />, p.note ?? '—', p.findings.length > 0 ? <ProblemLinks key="p" ids={p.findings} /> : '—'])} /><ItemButton item="doc_gap" /></Part>;
}
function AppTable(): ReactNode {
  const { analysis } = useAnalysis();
  const rows = analysis.checklist.filter(c => c.app.checks.length > 0);
  if (rows.length === 0) return null;
  return <Part title={s.checks}><Table head={[m.item, m.app]} rows={rows.map(c => [c.name,
    <ul key="a" className="an-tried">{c.app.checks.map(x => <li key={x.id}><AppLine x={x} screens={false} /></li>)}</ul>])} /></Part>;
}
// The problems this analysis argued; one it kept as it was has the verdict of the last analysis.
function VerdictTable(): ReactNode {
  const { report } = useAnalysis();
  const rows = report.findings.filter(f => f.problem?.verdict && !judgedEarlier(f.problem));
  if (rows.length === 0) return null;
  const often = rows.some(f => f.problem!.occurs);
  return <Part title={s.verdicts}><Table head={[t.fields.problem_id!, t.fields.result!, ...(often ? [t.fields.occurs!] : []), t.fields.reason!]} rows={rows.map(f => [
    <ProblemLinks key="p" ids={[f.id]} />, <Verdict key="v" f={f} />, ...(often ? [f.problem!.occurs ? <Occurs key="o" f={f} /> : '—'] : []), f.problem!.verdictReason ?? '—'])} /></Part>;
}

// The problems the summary chose to look at first, in its order, each with why.
export function Priorities({ heading = true }: { heading?: boolean }): ReactNode {
  const { analysis, findings, openFinding } = useAnalysis();
  const rows = analysis.priorities.flatMap(p => { const f = findings.get(p.finding); return f ? [{ f, reason: p.reason }] : []; });
  if (rows.length === 0) return heading ? null : <p className="an-empty">{t.first.noPriorities}</p>;
  const list = <ol className="an-priorities">{rows.map(({ f, reason }) => <li key={f.id}>
    <button type="button" className="linklike" data-open-finding={f.id} onClick={() => openFinding(f.id)}>{f.displayTitle ?? f.title}</button>
    <p className="an-priority-meta">{reason}</p>
    <p className="an-priority-marks"><span className="an-kind">{label(t.items, f.problem?.item ?? '')}</span> <span className="an-kind">{reportKo.severityBadge(label(reportKo.severity, f.severity))}</span> <Verdict f={f} /> <Occurs f={f} />{analysis.earlier && <> <Since f={f} /></>}</p>
  </li>)}</ol>;
  return heading ? <Part title={s.priorities}>{list}</Part> : list;
}
