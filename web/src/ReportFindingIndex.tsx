import type { ReactNode } from 'react';
import { REFERENCE_REASONS, type AnalysisReport, type Finding, type Observation } from './analysisReport';
import { reportKo as t } from './locales/report-ko';
import { codeLabels } from './locales/codeLabels';
import { sevRank } from './reportGroups';

// The judgements that take a finding out of the area counts (internal/report hiddenDisposition).
const JUDGED = new Set(['false_positive', 'suppressed', 'accepted_risk', 'fixed_by_user']);
const bySeverity = (a: Finding, b: Finding) => sevRank(b.severity) - sevRank(a.severity);

// One finding on one line: severity, title, where, and for an AI item the AI mark and how far it
// was checked (graded revisions); a row opens the finding in its own section.
// A graded default-list row may stand for the same tool result at other places (repeatKey): they
// fold under the row, each opening its own finding.
function Row({ f, open, ai, graded, repeats = [] }: { f: Finding; open: (id: string) => void; ai: boolean; graded: boolean; repeats?: Finding[] }) {
  const k = t.keyFacts;
  const place = f.places?.[0];
  const judged = graded && JUDGED.has(f.disposition);
  return <li data-severity={f.severity}>
    <span className="fi-severity">{t.severity[f.severity] ?? t.unknown}</span>
    <button type="button" className="fi-title" onClick={() => open(f.id)}>{f.displayTitle ?? f.title}</button>
    <span className="fi-meta">
      {place && <code>{place.path}:{place.start}</code>}
      {graded ? <>
        {ai && <span className="fi-ai">{k.producerModel}</span>}
        {judged ? <span>{codeLabels.dispositions[f.disposition] ?? f.disposition}</span>
          : ai && <span>{t.validation[f.validation] ?? f.validation}</span>}
      </> : <>
        {f.producer && <span>{f.producer === 'model' ? k.producerModel : k.producerTool}</span>}
        <span>{t.validation[f.validation] ?? f.validation}</span>
      </>}
    </span>
    {repeats.length > 0 && <details className="fi-places">
      <summary>{t.keyFacts.indexPlaces(repeats.length + 1)}</summary>
      <ul>{[f, ...repeats].map(x => <li key={x.id}>
        <button type="button" onClick={() => open(x.id)}><code>{x.places?.[0] ? `${x.places[0].path}:${x.places[0].start}` : '—'}</code></button>
      </li>)}</ul>
    </details>}
  </li>;
}

// Tool results whose first observation has the same analyzer, rule and message are one row of the
// default list (internal/report repeatKey); an AI item, and a result whose message is withheld, is
// always its own row.
function collapse(findings: Finding[], ai: Set<string>, observations: Map<string, Observation>) {
  const out: { f: Finding; repeats: Finding[] }[] = [];
  const first = new Map<string, number>();
  for (const f of findings) {
    const o = observations.get(f.observations[0] ?? '');
    const key = ai.has(f.id) || !o?.message ? '' : [o.tool ?? '', o.rule, o.message].join('\u0000');
    const at = key ? first.get(key) : undefined;
    if (at !== undefined) { out[at].repeats.push(f); continue; }
    if (key) first.set(key, out.length);
    out.push({ f, repeats: [] });
  }
  return out;
}

function Fold({ kind, title, children }: { kind: string; title: string; children: ReactNode }) {
  return <details className="fi-fold" data-fold={kind}>
    <summary>{title}</summary>
    {children}
  </details>;
}

// Every finding of the report, the most severe first. From builder 36 the open list is the default
// list (summary.areas counts it); the reference findings fold by reason and the findings a person's
// judgement closed fold after them, so every finding stays one fold away. Earlier revisions list
// every finding as before, refuted ones with their validation.
export function ReportFindingIndex({ report, open }: { report: AnalysisReport; open: (id: string) => void }) {
  if (report.findings.length === 0) return null;
  const k = t.keyFacts;
  const ai = new Set(report.sections?.codeReview.findings ?? []);
  const rows = [...report.findings].sort(bySeverity);
  if (!report.areas) {
    const refuted = rows.filter(f => f.validation === 'refuted').length;
    const heading = k.index(rows.length - refuted, refuted);
    return <section className="report-finding-index" aria-label={heading}>
      <h6>{heading}</h6>
      <ul>{rows.map(f => <Row key={f.id} f={f} open={open} ai={ai.has(f.id)} graded={false} />)}</ul>
    </section>;
  }
  const judged = rows.filter(f => JUDGED.has(f.disposition));
  const reference = rows.filter(f => !JUDGED.has(f.disposition) && f.reference);
  const shown = rows.filter(f => !JUDGED.has(f.disposition) && !f.reference);
  const lines = collapse(shown, ai, new Map(report.observations.map(o => [o.id, o])));
  const heading = lines.length < shown.length ? k.indexDefaultRows(shown.length, lines.length) : k.indexDefault(shown.length);
  // The structure and duplication measurements the area counts also hold are not findings.
  const metrics = report.observations.filter(o => o.metric && !o.suppressed);
  const measuresFolded = metrics.filter(o => o.reference).length;
  const row = (f: Finding) => <Row key={f.id} f={f} open={open} ai={ai.has(f.id)} graded />;
  return <section className="report-finding-index" aria-label={heading}>
    <h6>{heading}</h6>
    {metrics.length > 0 && <p className="fi-measures">{k.indexMeasures(metrics.length - measuresFolded, measuresFolded)}</p>}
    {lines.length > 0 && <ul>{lines.map(({ f, repeats }) => <Row key={f.id} f={f} open={open} ai={ai.has(f.id)} graded repeats={repeats} />)}</ul>}
    {reference.length > 0 && <Fold kind="reference" title={k.indexReference(reference.length)}>
      {REFERENCE_REASONS.map(code => {
        const group = reference.filter(f => f.reference === code);
        return group.length > 0 && <Fold key={code} kind={code} title={k.referenceReason(codeLabels.reference[code] ?? code, group.length)}>
          <ul className="fi-rows">{group.map(row)}</ul>
        </Fold>;
      })}
    </Fold>}
    {judged.length > 0 && <Fold kind="judged" title={k.indexJudged(judged.length)}>
      <ul className="fi-rows">{judged.map(row)}</ul>
    </Fold>}
  </section>;
}
