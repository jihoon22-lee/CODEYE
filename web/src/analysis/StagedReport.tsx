import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import type { AnalysisReport, Finding } from '../analysisReport';
import { FindingActionsContext, useJudgedFinding, useLandingGate, type FindingLinks } from '../FindingActions';
import { ComparisonSection } from '../HistoryView';
import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { reportKo } from '../locales/report-ko';
import { ReportIcon, ReportLayout } from '../ReportLayout';
import { ReportExports, ReportIdentity, ReportTasks, TextList, explainReason, type ReportHistory } from '../ReportParts';
import { BaseScanFiles } from '../ReportSections';
import { ReportSearch, focusReportFinding, focusReportSearchLocation } from '../ReportSearch';
import { useTabStrip } from '../scrollStrip';
import { AnalysisProvider, useAnalysis, type AnalysisView } from './context';
import { assessmentKo as k } from '../locales/assessment-ko';
import { AssessmentSummary } from './AssessmentSummary';
import { EarlierLine } from './Earlier';
import { Implementation } from './Implementation';
import { PROBLEM_ITEMS, RESULT_ITEMS, firstBy, nothingLookedAt, problemIndex, type ProblemItem, type ResultItem, type StageID, type StagedAnalysis } from './model';
import { NotDone, ReasonLines } from './NotDone';
import { ItemLead, ProblemList } from './Problems';
import { DocGap } from './Promises';
import { ResultCards } from './ResultCards';
import { StageComparison } from './StageComparison';
import { Priorities, StageIndex, StageRecords } from './Stages';
import './analysis.css';

type Tab = 'overview' | ResultItem | 'stages' | 'comparison';
const ICONS = { overview: 'overview', error: 'alert', vulnerability: 'secret', implementation: 'check', doc_gap: 'file', improvement: 'chart', not_done: 'clock',
  stages: 'terminal', comparison: 'jump' } as const;
// Where the screen should land once it is drawn: a finding, a stage's record or a checklist item.
type Target = { kind: 'finding' | 'stage' | 'checklist' | 'summary'; id: string };

// The report of a staged run (docs/REPORT.md#단계-보고서-화면). The first page answers what came out
// (six items) and what was done (thirteen stages); every item and the stages have a page of their own.
export function StagedReport({ report, analysis, history, links, comparison = false }: {
  report: AnalysisReport; analysis: StagedAnalysis; history?: ReportHistory; links?: FindingLinks; comparison?: boolean;
}) {
  const id = useId();
  const [tab, setTab] = useState<Tab>(comparison ? 'comparison' : 'overview');
  const [openStages, setOpenStages] = useState<ReadonlySet<StageID>>(new Set());
  const [target, setTarget] = useState<Target>();
  const assessment = analysis.assessment;
  const tabID = (key: Tab | 'detail') => `${id}-tab-${key}`;
  const panelID = (key: Tab | 'detail') => `report-section-${key}`;
  const tabs: Tab[] = [...(assessment ? [] : ['overview' as const]), ...RESULT_ITEMS, 'stages', ...(history ? ['comparison' as const] : [])];
  const findings = useMemo(() => new Map(report.findings.map(f => [f.id, f])), [report]);
  const commands = useMemo(() => new Map(analysis.commands.map(c => [c.id, c])), [analysis]);
  const index = useMemo(() => problemIndex(analysis), [analysis]);
  const { placeOf } = index;
  const compared = history?.load.state === 'ready' ? history.load.value.findings : undefined;
  const statuses = useMemo(() => firstBy(compared ?? [], x => x.findingID), [compared]);

  const detailFirst = assessment?.cases[0]?.finding;
  const defaultTab = (detailFirst && placeOf(detailFirst)?.item) || 'implementation';
  const returnPoint = useRef<{ id: string; top: number; fromLead: boolean } | null>(null);
  const lastDetail = useRef<Tab>(defaultTab);
  const summaryButton = (id: string, fromLead = false) => {
    const panel = document.getElementById(panelID('overview'));
    if (fromLead) {
      const link = [...panel?.querySelectorAll<HTMLButtonElement>('[data-lead-finding]') ?? []]
        .find(button => button.dataset.leadFinding === id);
      if (link) return link;
    }
    return [...panel?.querySelectorAll<HTMLElement>('[data-summary-id]') ?? []]
      .find(item => item.dataset.summaryId === id)?.querySelector<HTMLButtonElement>('.assessment-jump');
  };
  const backToSummary = (id: string) => {
    const origin = returnPoint.current?.id;
    setTarget({ kind: 'summary', id: origin && index.counterparts.get(id) === origin ? origin : id });
    setTab('overview');
  };
  useLayoutEffect(() => {
    if (assessment && tab !== 'overview') lastDetail.current = tab;
  }, [tab, assessment]);

  const openStage = (stage: StageID) => {
    setOpenStages(prev => new Set(prev).add(stage));
    setTab('stages');
    setTarget({ kind: 'stage', id: stage });
  };
  // A problem opens in the list of its item, a tool finding in the results of the static analysis stage.
  const openFinding: AnalysisView['openFinding'] = (finding, from) => {
    if (assessment && tab === 'overview') {
      const fromLead = from === 'lead';
      const button = summaryButton(finding, fromLead);
      returnPoint.current = button ? { id: finding, top: button.getBoundingClientRect().top, fromLead } : null;
    }
    const place = placeOf(finding);
    if (place) setTab(place.item);
    else {
      setOpenStages(prev => new Set(prev).add('static_analysis'));
      setTab('stages');
    }
    setTarget({ kind: 'finding', id: finding });
  };
  const select = (key: Tab) => {
    setTarget(undefined);
    setTab(key);
    const button = document.getElementById(tabID(key));
    button?.focus();
    if (assessment && tab === 'overview') {
      requestAnimationFrame(() => {
        button?.focus({ preventScroll: true });
        document.getElementById(panelID('detail'))?.scrollIntoView?.({ block: 'start' });
      });
    }
  };
  const openItem = (item: ResultItem) => {
    select(item);
    if (!assessment) document.getElementById(tabID(item))?.closest('article')?.scrollIntoView?.({ block: 'start' });
  };
  const openChecklist = (item: string) => { setTab('implementation'); setTarget({ kind: 'checklist', id: item }); };

  useLayoutEffect(() => {
    if (!target) return;
    const panel = document.getElementById(panelID(tab));
    if (target.kind === 'summary') {
      const ref = returnPoint.current;
      const node = summaryButton(target.id, ref?.id === target.id && ref.fromLead);
      focusReportSearchLocation(node ?? document.getElementById(tabID('overview')));
      if (node && ref?.id === target.id && ref.top > 0 && ref.top < window.innerHeight) {
        window.scrollBy(0, node.getBoundingClientRect().top - ref.top);
      }
    } else if (target.kind === 'finding') focusReportFinding(panel, target.id);
    else if (target.kind === 'stage') focusReportSearchLocation(document.getElementById(`analysis-stage-${target.id}`));
    else {
      const row = [...panel?.querySelectorAll<HTMLDetailsElement>('details[data-checklist]') ?? []].find(x => x.dataset.checklist === target.id);
      if (row) { row.open = true; focusReportSearchLocation(row.querySelector('summary')); }
    }
  }, [target]); // eslint-disable-line react-hooks/exhaustive-deps
  const strip = useTabStrip<HTMLDivElement>(tab);

  // The finding the address names, again once the current judgements arrive above it.
  const focus = links?.focus;
  const judgementsRead = history?.load.state === 'ready';
  const mayLand = useLandingGate(focus);
  useEffect(() => {
    if (focus && mayLand()) openFinding(focus);
  }, [focus, report, judgementsRead]); // eslint-disable-line react-hooks/exhaustive-deps
  const { onJudged, announcement } = useJudgedFinding(history, openFinding);

  const [goneReports] = useState(() => new Map<string, Promise<boolean>>());
  const view: AnalysisView = { report, analysis, api: history?.api, findings, commands, ...index, statuses, openFinding, openItem, openStage, openChecklist, goneReports,
    backToSummary: assessment ? backToSummary : undefined };
  const reveal = target?.kind === 'finding' && !placeOf(target.id) ? target : undefined;
  // An item nothing was looked at for shows a dash instead of a zero.
  const count = (key: Tab) => {
    if (!(key in analysis.results)) return undefined;
    const r = analysis.results[key as ResultItem];
    return r.count === 0 && 'lookedAt' in r && nothingLookedAt(analysis, r.lookedAt) ? '–' : r.count;
  };
  const title = (key: Tab) => t.items[key] ?? t.tabs[key]!;
  const onKey = (e: KeyboardEvent, i: number) => {
    const last = tabs.length - 1;
    const next = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? (i === last ? 0 : i + 1) : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? (i === 0 ? last : i - 1)
      : e.key === 'Home' ? 0 : e.key === 'End' ? last : null;
    if (next === null) return;
    e.preventDefault();
    select(tabs[next]!);
  };
  const listName = useCallback((f: Finding) => {
    const place = placeOf(f.id);
    return place ? t.items[place.item] + (place.list === 'fixed' ? ` · ${t.verdict.fixed}` : '') : undefined;
  }, [placeOf]);

  const bodies: Record<Tab, () => ReactNode> = {
    overview: () => <Overview />,
    ...(Object.fromEntries(PROBLEM_ITEMS.map(item => [item, () => <Problems item={item} history={history} />])) as Record<ProblemItem, () => ReactNode>),
    implementation: () => <>
      <ItemLead text={analysis.results.implementation.text} looked={analysis.results.implementation.lookedAt} />
      <Implementation reveal={target?.kind === 'checklist' ? target : undefined} />
    </>,
    not_done: () => <><ItemLead text={analysis.results.not_done.text} looked={[]} /><NotDone /></>,
    stages: () => <StageRecords open={openStages} history={history} reveal={reveal} toggle={stage => setOpenStages(prev => {
      const next = new Set(prev);
      if (!next.delete(stage)) next.add(stage);
      return next;
    })} />,
    comparison: () => history && <ComparisonSection load={history.load} reload={history.reload} land={comparison} lead={<StageComparison history={history} byPhase={!!assessment} />} />,
  };
  const summary = tab === 'overview';
  const readingTab = (overview: boolean) => {
    const next = overview ? 'overview' : lastDetail.current;
    const button = document.getElementById(tabID(overview ? 'overview' : 'detail'));
    if (overview && returnPoint.current && !summary) {
      backToSummary(returnPoint.current.id);
      return;
    }
    setTarget(undefined);
    setTab(next);
    button?.focus();
    button?.closest('article')?.scrollIntoView?.({ block: 'start' });
  };
  const onReadingKey = (e: KeyboardEvent) => {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) return;
    e.preventDefault();
    const overview = e.key === 'Home' || e.key !== 'End' && !summary;
    if (overview && returnPoint.current) returnPoint.current = null;
    readingTab(overview);
  };
  const topics = <div ref={strip} role="tablist" aria-label={t.tabs.label} className="nav report-tabs scroll-strip">{tabs.map((key, i) =>
    <button key={key} type="button" role="tab" id={tabID(key)} aria-selected={tab === key} aria-controls={panelID(key)} tabIndex={tab === key ? 0 : -1}
      className={tab === key ? 'nav-link active' : 'nav-link'} onClick={() => select(key)} onKeyDown={e => onKey(e, i)}>
      <ReportIcon name={ICONS[key]} /><span>{title(key)}</span>{count(key) !== undefined && <small className="report-rail-count" aria-hidden="true">{count(key)}</small>}
    </button>)}</div>;
  const panels = tabs.map(key => <section key={key} id={panelID(key)} role="tabpanel" aria-labelledby={tabID(key)} hidden={tab !== key} tabIndex={0}
    className={key === 'overview' ? undefined : 'card report-card report-tab-content'}>
    {tab === key && (key === 'overview' ? bodies[key]() : <div className="card-body">{key !== 'comparison' && <h5>{title(key)}</h5>}{bodies[key]()}</div>)}
  </section>);
  return <FindingActionsContext value={{ report, history, linked: focus, href: links?.href, onJudged }}>
    <AnalysisProvider value={view}>
      <p role="status" className="visually-hidden">{announcement}</p>
      <ReportLayout report={report} className={assessment ? 'sectioned-report staged-report assessment-report' : 'sectioned-report staged-report'}
        facts={assessment ? <></> : <Lead />} rail={<>
        {assessment ? <div role="tablist" aria-label={k.switch} className="assessment-tabs" onKeyDown={onReadingKey}>
          <button type="button" id={tabID('overview')} role="tab" aria-selected={summary} aria-controls={panelID('overview')} tabIndex={summary ? 0 : -1}
            onClick={() => readingTab(true)}>{k.summary}</button>
          <button type="button" id={tabID('detail')} role="tab" aria-selected={!summary} aria-controls={panelID('detail')} tabIndex={summary ? -1 : 0}
            onClick={() => readingTab(false)}>{k.detail}</button>
        </div> : topics}
        {report.findings.length > 0 && <ReportSearch key={report.runID + ':' + report.revision} report={report} listName={listName}
          navigate={found => { if (found.kind === 'finding') openFinding(found.id); }} />}
      </>}>
        {assessment ? <>
          <section id={panelID('overview')} role="tabpanel" aria-labelledby={tabID('overview')} hidden={!summary} tabIndex={0}>
            {summary && <AssessmentSummary change={<ChangeLine />} baseline={history?.load.state === 'ready' ? history.load.value : undefined}
              compare={history ? () => select('comparison') : undefined} />}
          </section>
          <section className="assessment-details" id={panelID('detail')} role="tabpanel" aria-labelledby={tabID('detail')} hidden={summary} tabIndex={0}>
            {topics}{panels}
          </section>
        </> : panels}
        <details className="report-section">
          <summary><strong>{t.tabs.details}</strong></summary>
          <p>{reportKo.revision(report.revision)}</p>
          {assessment && <div className="assessment-revision">
            <span>{k.procedural} <code>{assessment.revision.workflow}</code></span>
            <span>{k.format} <code>{assessment.revision.report}</code></span>
            <span>{k.guide} <code>{assessment.revision.guide}</code></span>
          </div>}
          <ReportIdentity report={report} showStatus={false} />
          <BaseScan />
          <p>{reportKo.snapshot} <code>{report.snapshot}</code></p>
          {report.limitations.length > 0 && <section>
            <h6>{reportKo.scope}</h6>
            <TextList values={report.limitations.map(explainReason)} />
          </section>}
          <ReportTasks report={report} technical />
        </details>
        <ReportExports report={report} />
      </ReportLayout>
    </AnalysisProvider>
  </FindingActionsContext>;
}

// The paragraph of the summary stage, or why there is none; then what became of the problems of the
// last analysis or, for a pull request, what of the change was looked at.
function Lead() {
  const { overview, stages } = useAnalysis().analysis;
  const summary = stages.find(s => s.id === 'summary');
  return <>
    {overview ? <p className="an-overview">{overview}</p>
      : <div className="an-overview"><p>{t.first.noOverview}</p>{summary && <ReasonLines reason={summary.reason} unblock={summary.unblock} />}</div>}
    <EarlierLine />
    <ChangeLine />
  </>;
}

function ChangeLine() {
  const { analysis, report: { changeScope: scope } } = useAnalysis();
  if (!scope) return null;
  const c = t.change;
  const outside = PROBLEM_ITEMS.reduce((n, item) => n + analysis.results[item].outside.length, 0);
  return <p className="an-change small" data-change-scope={scope.state}>
    {scope.state === 'computed' ? c.computed(scope.files, scope.added, scope.removed)
      : scope.state === 'unavailable' ? c.wholeFiles(label(c.unavailable, scope.unavailable!)) : c.notRecorded}
    {scope.files > scope.listed && <> {c.filesLeft(scope.files - scope.listed)}</>}
    {outside > 0 && <> {c.outsideCount(outside)}</>}
  </p>;
}

// The secrets scan of the files as they were before the pull request.
function BaseScan() {
  const scan = useAnalysis().report.changeScope?.baseScan;
  if (!scan || scan.files === 0) return null;
  return <p data-base-scan="">{t.change.baseScan(scan.files, scan.clean, scan.flagged, scan.notScanned)}<BaseScanFiles scan={scan} /></p>;
}

function Problems({ item, history }: { item: ProblemItem; history?: ReportHistory }) {
  return <ItemPage item={item}>{item === 'doc_gap' ? <DocGap history={history} /> : <ProblemList item={item} history={history} />}</ItemPage>;
}
function ItemPage({ item, children }: { item: ProblemItem; children: ReactNode }) {
  const { results } = useAnalysis().analysis;
  return <><ItemLead text={results[item].text} looked={results[item].lookedAt} />{children}</>;
}

// The first page: what came out and the problems to look at first, then what was done. A wide page
// puts what was done beside them.
function Overview() {
  const headings = useId();
  return <div className="an-first">
    <section aria-labelledby={`${headings}-results`} className="an-first-results"><h5 id={`${headings}-results`}>{t.first.results}</h5><ResultCards /></section>
    <section aria-labelledby={`${headings}-first`} className="an-first-priorities"><h5 id={`${headings}-first`}>{t.first.priorities}</h5><Priorities heading={false} /></section>
    <section aria-labelledby={`${headings}-stages`} className="an-first-stages"><h5 id={`${headings}-stages`}>{t.first.stages}</h5><StageIndex /></section>
  </div>;
}
