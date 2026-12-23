import { ReadingGuide } from './ReportGlossary';
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import type { Api } from './api';
import type { AnalysisReport } from './analysisReport';
import { describeError, type ErrorText } from './format';
import { LoadError, Skeleton } from './LoadState';
import { ComparisonSection, type ComparisonLoad } from './HistoryView';
import { reportKo as t } from './locales/report-ko';
import { ReportIdentity, FindingList, ReportCalls, ReportCounts, ReportExports, ReportReviewStatus, ReportScope, ReportSourceContext, ReportTasks, TextList, explainReason, type ReportHistory } from './ReportParts';
import { ReportGroup, ReportIcon, ReportLayout } from './ReportLayout';
import { SectionedReport } from './ReportSections';
import { StagedReport } from './analysis/StagedReport';
import { useTabStrip } from './scrollStrip';
import { ReportSearch, focusReportFinding } from './ReportSearch';
import { FindingActionsContext, useJudgedFinding, useLandingGate, type FindingLinks } from './FindingActions';
import { findingActionsKo as fa } from './locales/finding-actions-ko';
import { findingPlacement } from './reportGroups';

export type { ReportHistory } from './ReportParts';

// A staged run's report has its own screen; every other report keeps the sectioned one.
// comparison: open the report at its comparison with the baseline (a trend link).
export function ReportDocument({ report, history, links, comparison = false }: { report: AnalysisReport; history?: ReportHistory; links?: FindingLinks; comparison?: boolean }) {
  return <ReportSourceContext value={report.sourceBase}>
    {report.analysis ? <StagedReport report={report} analysis={report.analysis} history={history} links={links} comparison={comparison} />
      : report.sections ? <SectionedReport report={report} sections={report.sections} history={history} links={links} comparison={comparison} /> : <FlatReport report={report} history={history} links={links} comparison={comparison} />}
  </ReportSourceContext>;
}

// Revisions published before the analysis sections keep this flat layout.
function FlatReport({ report, history, links, comparison = false }: { report: AnalysisReport; history?: ReportHistory; links?: FindingLinks; comparison?: boolean }) {
  const findingList = useRef<HTMLDivElement>(null);
  const [finding, setFinding] = useState<{ id: string }>();
  useLayoutEffect(() => {
    if (finding) focusReportFinding(findingList.current, finding.id);
  }, [finding]);
  const focus = links?.focus;
  // Again once the current judgements arrive: they may move the finding to another list.
  const judgementsRead = history?.load.state === 'ready';
  const mayLand = useLandingGate(focus);
  useEffect(() => {
    if (focus && report.findings.some(f => f.id === focus) && mayLand()) setFinding({ id: focus });
  }, [focus, report, judgementsRead]);
  const { onJudged, announcement } = useJudgedFinding(history, id => setFinding({ id }));
  const strip = useTabStrip<HTMLElement>('');
  const rail = <nav ref={strip} aria-label={t.title} className="nav report-tabs scroll-strip">
    <button type="button" className="nav-link" aria-controls="report-findings" onClick={() => document.getElementById('report-findings')?.focus()}>
      <ReportIcon name="findings" /><span>{t.findings}</span>
    </button>
    <button type="button" className="nav-link" aria-controls="report-inputs" onClick={() => {
      const details = document.getElementById('report-inputs') as HTMLDetailsElement | null;
      if (details) {
        details.open = true;
        details.querySelector('summary')?.focus();
      }
    }}>
      <ReportIcon name="file" /><span>{t.reading.provenance}</span>
    </button>
    <button type="button" className="nav-link" aria-controls="report-exports" onClick={() => document.getElementById('report-exports')?.focus()}>
      <ReportIcon name="jump" /><span>{t.exports}</span>
    </button>
  </nav>;
  return (
    <FindingActionsContext value={{ report, history, linked: focus, href: links?.href, onJudged }}>
    <p role="status" className="visually-hidden">{announcement}</p>
    <ReportLayout report={report} rail={<>
      {rail}
      {report.findings.length > 0 && <ReportSearch key={report.runID + ':' + report.revision} report={report}
        navigate={target => { if (target.kind === 'finding') setFinding({ id: target.id }); }} />}
    </>}>
      <ReadingGuide />
      <ReportGroup title={t.findings} tone="neutral" icon="findings" id="report-findings">
        <div ref={findingList}><FindingList findings={report.findings} history={history} empty={t.empty} reveal={finding} /></div>
      </ReportGroup>
      <ReportGroup title={t.reading.operations} tone="neutral" icon="chart"><ReportReviewStatus report={report} /><ReportCounts report={report} /></ReportGroup>
      {report.limitations.length > 0 && (
        <ReportGroup title={t.scope} tone="pending" icon="alert">
          <div className="card report-card"><div className="card-body"><TextList values={report.limitations.map(explainReason)} /></div></div>
        </ReportGroup>
      )}
      {history && <ComparisonSection load={history.load} reload={history.reload} land={comparison} />}
      <details className="report-section" id="report-inputs">
        <summary>{t.reading.provenance}</summary>
        <ReportIdentity report={report} />
        <p>{t.snapshot} <code>{report.snapshot}</code></p>
        <ReportScope report={report} />
        <ReportCalls report={report} />
        <ReportTasks report={report} />
      </details>
      {report.observations.length > 0 && (
        <details className="report-section">
          <summary>
            {t.observations} ({report.observations.length})
          </summary>
          <ul>
            {report.observations.map((o) => (
              <li key={o.id}>
                <code>{o.rule}</code> {o.message} {o.metric && <small>({t.metricMarker(o.metric.value, o.metric.threshold)})</small>} <small>{o.path ?? o.state}</small>
              </li>
            ))}
          </ul>
        </details>
      )}
      <ReportExports report={report} />
    </ReportLayout>
    </FindingActionsContext>
  );
}

// The report of a finished run opens by itself; extra renders above it (the improvement hints)
// and onReport is told of it.
// baseline: the run the address names as the comparison base (null: the server's default).
// finding: the finding the address names; findingHref: the address of a finding of this run or another.
export function ReportPanel({ api, runID, extra, claimReportLanding, baseline = null, finding = null, findingHref, comparison = false, onReport }: {
  api: Api; runID: string; extra?: (report: AnalysisReport) => ReactNode; onReport?: (report: AnalysisReport) => void; claimReportLanding?: (runId: string) => boolean; baseline?: string | null;
  finding?: string | null; findingHref?: FindingLinks['href']; comparison?: boolean;
}) {
  const [requested, setRequested] = useState(1);
  const [report, setReport] = useState<AnalysisReport | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [load, setLoad] = useState<ComparisonLoad>({ state: 'loading' });
  const [loads, setLoads] = useState(0);
  const reload = useCallback(() => setLoads((n) => n + 1), []);
  const revision = report?.revision;
  // A finding link lands on the finding and a trend link on the comparison, not on the report's heading.
  const landing = finding || comparison ? undefined : claimReportLanding;
  const attachReport = useCallback((container: HTMLDivElement | null) => {
    if (!landing || !container) return;
    const reveal = () => {
      if (document.visibilityState === 'hidden') return;
      document.removeEventListener('visibilitychange', reveal);
      const heading = container.querySelector<HTMLElement>('.report-name');
      if (!heading || !landing(runID)) return;
      heading.tabIndex = -1;
      heading.focus({ preventScroll: true });
      heading.closest('article')?.scrollIntoView?.({ block: 'start', behavior: 'instant' });
    };
    if (document.visibilityState === 'hidden') {
      document.addEventListener('visibilitychange', reveal);
      return () => document.removeEventListener('visibilitychange', reveal);
    }
    reveal();
  }, [landing, runID]);
  useEffect(() => {
    if (revision === undefined) return;
    // The comparison is of the revision shown, never of a newer one published meanwhile.
    const controller = new AbortController();
    api.getComparison(runID, revision, controller.signal, baseline).then(
      (value) => setLoad({ state: 'ready', value }),
      (err) => {
        if (!controller.signal.aborted) setLoad({ state: 'failed', error: describeError(err) });
      },
    );
    return () => controller.abort();
  }, [api, runID, revision, loads, baseline]);
  useEffect(() => {
    if (!requested) return;
    const controller = new AbortController();
    api
      .getReport(runID, controller.signal)
      .then((value) => {
        if (controller.signal.aborted) return;
        setReport(value);
        onReport?.(value);
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(describeError(err));
      });
    return () => controller.abort();
  }, [api, runID, requested]); // eslint-disable-line react-hooks/exhaustive-deps
  const placement = finding && report ? findingPlacement(report, finding) : null;
  if (report) return <>
    {placement === 'missing' && <p role="alert" className="notice">{fa.notInRevision(report.revision, finding!)}</p>}
    {placement === 'unlisted' && <p role="alert" className="notice">{fa.notShown(finding!)}</p>}
    <div ref={attachReport}><ReportDocument report={report} history={{ load, api, reload }} links={{ focus: placement === 'shown' ? finding : null, href: findingHref }} comparison={comparison} /></div>
    {extra?.(report)}
  </>;
  // The same loading and failure shapes as every other screen (LoadState.tsx).
  return (
    <section>
      {error ? <LoadError error={error} onRetry={() => { setError(null); setRequested(requested + 1); }} retryLabel={t.retry} />
        : <Skeleton label={t.loading} shape="block" />}
    </section>
  );
}
