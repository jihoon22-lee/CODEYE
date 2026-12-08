import type { AnalysisReport } from './analysisReport';
import { reportKo as t } from './locales/report-ko';
import { sevRank } from './reportGroups';

// Every finding of the report in one list, the most severe first: severity, title, where, who
// found it and how far it was checked. A row opens the finding in its own section. Refuted findings
// stay in the list with their validation, so a count here matches the findings the sections hold.
export function ReportFindingIndex({ report, open }: { report: AnalysisReport; open: (id: string) => void }) {
  if (report.findings.length === 0) return null;
  const rows = [...report.findings].sort((a, b) => sevRank(b.severity) - sevRank(a.severity));
  const k = t.keyFacts;
  const refuted = rows.filter(f => f.validation === 'refuted').length;
  const heading = k.index(rows.length - refuted, refuted);
  return <section className="report-finding-index" aria-label={heading}>
    <h6>{heading}</h6>
    <ul>
      {rows.map(f => {
        const place = f.places?.[0];
        return <li key={f.id} data-severity={f.severity}>
          <span className="fi-severity">{t.severity[f.severity] ?? t.unknown}</span>
          <button type="button" className="fi-title" onClick={() => open(f.id)}>{f.displayTitle ?? f.title}</button>
          <span className="fi-meta">
            {place && <code>{place.path}:{place.start}</code>}
            {f.producer && <span>{f.producer === 'model' ? k.producerModel : k.producerTool}</span>}
            <span>{t.validation[f.validation] ?? f.validation}</span>
          </span>
        </li>;
      })}
    </ul>
  </section>;
}
