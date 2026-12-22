import { Fragment, useLayoutEffect, useRef, type ReactNode, type RefObject } from 'react';
import { AREAS, REFERENCE_REASONS, aiReviewRan, sourceEvidenceURL, type AnalysisReport } from './analysisReport';
import { codeLabels } from './locales/codeLabels';
import type { Citation } from './parseReportSections';
import { reportKo as t } from './locales/report-ko';
import { ko as app } from './locales/ko';
import { formatReportInstant, runStatusLabel } from './format';
import '../../internal/report/reportui/font.css';
import '../../internal/report/reportui/tabler.css';
import '../../internal/report/reportui/report.css';
import './report.css';
import '../../internal/report/reportui/workbench.css';
import '../../internal/report/reportui/actions.css';

type IconName = 'alert' | 'chart' | 'check' | 'chevron' | 'clock' | 'code' | 'external' | 'file' | 'findings' | 'jump' | 'mark' | 'overview' | 'secret' | 'server' | 'terminal';

export function ReportIcon({ name }: { name: IconName }) {
  return <span className={`icon report-icon report-icon-${name}`} aria-hidden="true" />;
}

// The sticky tab bar's height as it is drawn (its tabs wrap, a scrollbar or the open search
// make it taller), kept in --report-rail-height for the scroll margins that clear the bar.
// The stylesheet's default holds until the bar has been measured.
export function useRailHeight(article: RefObject<HTMLElement | null>, rail: RefObject<HTMLElement | null>, present: boolean) {
  useLayoutEffect(() => {
    const bar = rail.current, host = article.current;
    if (!present || !bar || !host) return;
    const measure = () => {
      const height = bar.getBoundingClientRect().height;
      if (height > 0) host.style.setProperty('--report-rail-height', height + 'px');
    };
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(bar);
    return () => observer.disconnect();
  }, [article, rail, present]);
}

// The result in numbers, read from the structured findings: how many, how severe, how many were refuted
// and how many parts of the analysis have a gap. A count of zero gaps is not a pass (the gap list says what ran).
const SEVERITY_ORDER = ['critical', 'high', 'medium', 'low', 'info'];
// From builder 36 the numbers are the stored area counts (summary.areas): the default list by area
// (a dash for an AI review that did not run), the stored gap count, then one folded line with the
// reference count and its reasons.
function AreaFacts({ report, areas }: { report: AnalysisReport; areas: NonNullable<AnalysisReport['areas']> }) {
  const gaps = areas.gaps;
  const reasons = REFERENCE_REASONS.filter(code => (areas.byReason[code] ?? 0) > 0);
  const shown = (area: typeof AREAS[number]) => area === 'code_review' && !aiReviewRan(report) ? '—' : areas[area];
  return <div className="report-keyfacts-block">
    <dl className="report-keyfacts kf-areas" aria-label={t.keyFacts.label}>
      {AREAS.map(area => <div key={area} className="kf-area"><dt>{codeLabels.areas[area]}</dt><dd data-area={area}>{shown(area)}</dd></div>)}
      <div className={gaps > 0 ? 'kf-gaps kf-warn' : 'kf-gaps'}><dt>{t.keyFacts.gaps}</dt><dd>{gaps}</dd></div>
    </dl>
    <details className="kf-reference">
      <summary>{codeLabels.areas.reference} <b data-area="reference">{areas.reference}</b></summary>
      {reasons.length > 0 && <ul>{reasons.map(code => <li key={code}>{codeLabels.reference[code]} <b>{areas.byReason[code]}</b></li>)}</ul>}
    </details>
  </div>;
}

export function ReportKeyFacts({ report }: { report: AnalysisReport }) {
  if (report.areas) return <AreaFacts report={report} areas={report.areas} />;
  const open = report.findings.filter(f => f.validation !== 'refuted');
  const refuted = report.findings.length - open.length;
  const gaps = report.sections?.gaps.length ?? null;
  const known = SEVERITY_ORDER.filter(k => open.some(f => f.severity === k));
  const other = open.filter(f => !SEVERITY_ORDER.includes(f.severity)).length;
  return <dl className="report-keyfacts" aria-label={t.keyFacts.label}>
    <div className="kf-total"><dt>{t.keyFacts.findings}</dt><dd>{open.length}</dd></div>
    {known.map(k => <div key={k} className={`kf-severity kf-${k}`}><dt>{t.severity[k]}</dt><dd>{open.filter(f => f.severity === k).length}</dd></div>)}
    {other > 0 && <div className="kf-severity"><dt>{t.unknown}</dt><dd>{other}</dd></div>}
    {refuted > 0 && <div><dt>{t.keyFacts.refuted}</dt><dd>{refuted}</dd></div>}
    {gaps !== null && <div className={gaps > 0 ? 'kf-gaps kf-warn' : 'kf-gaps'}><dt>{t.keyFacts.gaps}</dt><dd>{gaps}</dd></div>}
  </dl>;
}

// facts: what the hero says of the result below the run's times; the finding counts by default.
export function ReportLayout({ report, rail, children, className = '', purpose, facts }: {
  report: AnalysisReport; rail?: ReactNode; children: ReactNode; className?: string; purpose?: Citation; facts?: ReactNode;
}) {
  const name = report.project?.name;
  // A report without the stages is read by another section of the guide.
  const guide = report.analysis ? app.help.report : app.help.earlierReport;
  const start = report.project?.start;
  const finish = report.project?.finish;
  const startedAt = Date.parse(start ?? '');
  const finishedAt = Date.parse(finish ?? '');
  const end = finish && Number.isFinite(finishedAt) ? {label: t.finish, time: finish} :
    report.published && Number.isFinite(Date.parse(report.published)) ? {label: t.published, time: report.published} : null;
  const duration = Number.isFinite(startedAt) && Number.isFinite(finishedAt) && finishedAt >= startedAt
    ? Math.round((finishedAt - startedAt) / 1000) : null;
  const purposeLink = purpose && sourceEvidenceURL(report.sourceBase, purpose.path, purpose.line, purpose.end);
  const purposeLocation = purpose && <code>{purpose.path}:{purpose.line}</code>;
  const article = useRef<HTMLElement>(null);
  const bar = useRef<HTMLElement>(null);
  useRailHeight(article, bar, Boolean(rail));
  return (
    <article ref={article} className={`report-document review-theme web-report ${className}`} aria-label={t.title}>
      <div className="report-layout">
        {rail && <aside ref={bar} className="report-rail">
          <div className="report-brand"><span className="report-mark"><ReportIcon name="mark" /></span><strong>{t.title}</strong>
            <a className="report-help" href={guide} target="_blank" rel="noopener noreferrer">{app.help.label}</a></div>
          {rail}
        </aside>}
        <div className="report-main">
          <header className="report-hero">
            {/* The rail already says this is the analysis report; the kicker says it only without one. */}
            {(!name || !rail) && <p className="report-kicker">{name ? t.title : t.revision(report.revision)}</p>}
            <h4 className="report-name">{name || t.title}</h4>
            {purpose?.excerpt && <details className="report-purpose"><summary>{t.projectIntro}</summary><p>
              {purpose.excerpt.text.trim()}{' '}
              {purposeLink ? <a href={purposeLink} target="_blank" rel="noopener noreferrer">{purposeLocation}</a> : purposeLocation}
            </p></details>}
            {report.project?.source && <div className="report-hero-source"><span>{t.target}</span><code>
              {report.project.source.split(/(?<=\/)/).map((part, i) => <Fragment key={i}>{i > 0 && <wbr />}{part}</Fragment>)}
            </code></div>}
            <div className="report-verdict" data-status={report.status}>
              <span className="badge"><ReportIcon name={report.status === 'completed' ? 'check' : 'clock'} />
                {Object.hasOwn(t.executionStatuses, report.status) ? t.executionStatuses[report.status] : t.executionStatus(runStatusLabel(report.status))}</span>
              {start && Number.isFinite(startedAt) && <span className="report-hero-time"><b>{t.start}</b> <time dateTime={start}>{formatReportInstant(start)}</time></span>}
              {end && <span className="report-hero-time"><b>{end.label}</b> <time dateTime={end.time}>{formatReportInstant(end.time)}</time></span>}
              {duration !== null && <span className="report-hero-time"><b>{t.duration}</b> {t.durationValue(duration)}</span>}
              {report.commit && <span className="report-hero-time"><b>{t.commit}</b> <code title={report.commit}>{report.commit.slice(0, 12)}</code></span>}
              {/* A narrow report hides the rail's brand line; the help link moves here (report.css). */}
              {rail && <a className="report-help report-help-narrow" href={guide} target="_blank" rel="noopener noreferrer">{app.help.label}</a>}
            </div>
            {facts ?? <ReportKeyFacts report={report} />}
          </header>
          {children}
        </div>
      </div>
    </article>
  );
}

export function ReportGroup({ title, tone, icon, children, id }: {
  title: string; tone: 'pending' | 'neutral'; icon: IconName; children: ReactNode; id?: string;
}) {
  return <section className="report-group" data-tone={tone}>
    <header className="report-group-title">
      <span className="report-group-mark"><ReportIcon name={icon} /></span>
      <h6 id={id} tabIndex={id ? -1 : undefined}>{title}</h6>
    </header>
    <div className="report-cards">{children}</div>
  </section>;
}

export function ReportAction({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return <button type="button" className="btn btn-sm btn-ghost-primary report-card-action" onClick={onClick}>
    {children}<ReportIcon name="jump" />
  </button>;
}
