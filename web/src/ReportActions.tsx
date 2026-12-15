import type { ReactNode } from 'react';
import { aiReviewRan, type AnalysisReport, type Finding, type Observation } from './analysisReport';
import type { DiagnosticTriage, OpeningNote, Sections } from './parseReportSections';
import { CitedTextAbsent, Citations, FindingSourceLink, PinnedSourceLink, ReportPath, ReportPreview, explainReason, label, sourceLocation } from './ReportParts';
import { ReportIcon } from './ReportLayout';
import { analysisCoverage, noneText, type CheckCoverage } from './checkCoverage';
import { inlineComparisonCode } from './ProjectOverview';
import { type ActionPlan, DIAGNOSTIC_PLACES, MISMATCH_SHOWN } from './reportActions';
import { findingHypothesisNotShipped, findingNotShipped, regularStaticLanguages, ruleGroups, severityOf, type RuleGroup } from './reportGroups';
import { codeText } from './locales/codeLabels';
import { reportKo as t, diagnosticDescription } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { reasonWithHint } from './reasonHints';

const tone = (f: Finding) => f.validation === 'supported' || f.validation === 'reproduced' ? 'ready' : 'attention';

function Fold({ id, title, children }: { id?: string; title: string; children: ReactNode }) {
  return <details className="report-more report-action-fold" id={id}>
    <summary><ReportIcon name="chevron" />{title}</summary>
    <div className="report-more-body">{children}</div>
  </details>;
}

function Row({ name, children }: { name: string; children: ReactNode }) {
  return <div><dt>{name}</dt><dd>{children}</dd></div>;
}

// Two review roles may restate one assumption. Model prose is Korean by contract.
// Merge only equal statuses and equal normalized statements, so distinct conditions
// sharing evidence stay separate. Keep the first wording for the card.
function uniqueActionConditions(conditions: Finding['conditions']): Finding['conditions'] {
  const seen = new Set<string>();
  return conditions.filter(c => {
    const statement = c.statement.split(/\p{White_Space}+/u).filter(Boolean).join(' ')
      .replace(/[.。]+$/u, '').replace(/하는 경우$/u, '한다');
    const key = JSON.stringify([c.status, statement]);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

// A tool result on a graded opening (builder 36 on) carries the word "도구" where an AI item
// carries its judgement.
function ActionCard({ f, included, openFinding, tool = false }: { f: Finding; included: boolean; openFinding: (id: string) => void; tool?: boolean }) {
  // A tool result shows what the tool reported and where; the template sentences of a tool finding
  // add nothing to it.
  const text = (value: string) => included && !tool && value.trim() !== '' ? value : '';
  const code = f.evidence.find(e => e.kind === 'code' && e.path && e.lines && !f.counter.includes(e.id));
  const stored = included ? code : undefined;
  const location = code?.path && code.lines ? sourceLocation(code.path, code.lines.start, code.lines.end) : f.locations[0];
  const conditions = included ? uniqueActionConditions(f.conditions).filter(c => text(c.statement)) : [];
  const impact = text(f.impact);
  const recommendation = text(f.recommendation);
  const checks = f.verification.filter(text);
  const limits = f.limitations.filter(text);
  return <article className="card report-action-card" data-finding-card={f.id} data-severity={f.severity} data-validation={f.validation}>
    <div className="card-body">
      <header className="report-action-head">
        <h6>{f.displayTitle ?? f.title}</h6>
        <p className="report-action-badges">
          {tool ? <span className="report-status-badge" data-tone="neutral" data-producer="tool">{t.keyFacts.producerTool}</span>
            : <span className="report-status-badge" data-tone={tone(f)}>{label(t.validation, f.validation)}</span>}
          <CitedTextAbsent finding={f} />
          <span className="report-action-severity">{a.severity(label(t.severity, f.severity))}</span>
        </p>
      </header>
      {(conditions.length > 0 || impact) && <dl className="report-action-rows">
        {conditions.map((c, i) => <Row key={i} name={Object.hasOwn(a.conditions, c.status) ? a.conditions[c.status] : a.conditions.other}>{c.statement}</Row>)}
        {impact && <Row name={a.impact}>{impact}</Row>}
      </dl>}
      {stored?.excerpt && stored.path && stored.lines
        ? <><ReportPreview path={stored.path} start={stored.lines.start} end={stored.lines.end} excerpt={stored.excerpt} title={f.displayTitle ?? f.title} />
          <PinnedSourceLink path={stored.path} start={stored.lines.start} end={stored.lines.end} fallback={undefined} /></>
        : code && included ? <FindingSourceLink evidence={code} />
        : location && <p className="report-action-location"><ReportPath value={location} /></p>}
      {(recommendation || checks.length > 0 || limits.length > 0) && <dl className="report-action-rows">
        {recommendation && <Row name={a.recommendation}>{recommendation}</Row>}
        {checks.map((c, i) => <Row key={i} name={a.verification}>{c}</Row>)}
        {limits.length > 0 && <Row name={a.limitation}>{limits.map(explainReason).join(' ')}</Row>}
      </dl>}
      <button type="button" className="btn btn-sm btn-ghost-primary report-card-action" onClick={() => openFinding(f.id)}>
        {tool ? a.resultLink : a.evidenceLink(f.evidence.length - f.counter.length, f.counter.length)}<ReportIcon name="jump" />
      </button>
    </div>
  </article>;
}

type Comparison = Sections['documents']['comparisons'][number];

function MismatchCard({ index, comparison: c, sections, included, openComparison }: {
  index: number; comparison: Comparison; sections: Sections; included: boolean; openComparison: (index: number) => void;
}) {
  const citations = sections.documents.citations;
  return <article className="card report-action-card report-mismatch-card" data-comparison={c.status}>
    <div className="card-body">
      <header className="report-action-head">
        <h6>{included && c.statement.trim() ? c.statement : a.withheldBehavior(index + 1)}</h6>
        <p className="report-action-badges">
          <span className="report-status-badge" data-tone={c.status === 'mismatch' ? 'attention' : 'partial'}>{label(t.reading.comparisonStatus, c.status)}</span>
          <small className="report-group-note" role="note">{a.interpretation}</small>
        </p>
      </header>
      <dl className="report-action-rows">
        {included && c.reason.trim() && <Row name={a.observed}>{inlineComparisonCode(c.reason)}</Row>}
        {c.scope !== '.' && <Row name={a.appliesTo}><code>{c.scope}</code></Row>}
        {c.documentRefs.length > 0 && <Row name={a.documentLocation}><Citations catalog={citations} refs={c.documentRefs} showLocation /></Row>}
        {c.codeRefs.length > 0 && <Row name={a.codeLocation}><Citations catalog={citations} refs={c.codeRefs} showLocation /></Row>}
      </dl>
      <button type="button" className="btn btn-sm btn-ghost-primary report-card-action" onClick={() => openComparison(index)}>
        {a.openComparison}<ReportIcon name="jump" />
      </button>
    </div>
  </article>;
}

function CandidateList({ title, note, findings, included, openFinding }: {
  title: string; note: string; findings: Finding[]; included: boolean; openFinding: (id: string) => void;
}) {
  if (findings.length === 0) return null;
  return <Fold title={title}>
    <p>{note}</p>
    <ul className="report-action-list">{findings.map(f => {
      const notShipped = findingNotShipped(f);
      const next = included && !notShipped ? f.verification.find(v => v.trim()) : undefined;
      return <li key={f.id}>
        <div className="report-action-list-head">
          <strong>{f.displayTitle ?? f.title}</strong>
          <span className="report-status-badge" data-tone={tone(f)}>{label(t.validation, f.validation)}</span>
          <CitedTextAbsent finding={f} />
          <span className="report-action-severity">{a.severity(label(t.severity, f.severity))}</span>
        </div>
        {f.locations[0] && <ReportPath value={f.locations[0]} />}
        {notShipped && <p><strong>{a.notShippedLabel}</strong> {a.notShippedText}</p>}
        {findingHypothesisNotShipped(f) && <p><strong>{a.hypothesisNotShippedLabel}</strong> {a.hypothesisNotShippedText}</p>}
        {next && <p><strong>{a.verification}</strong> {next}</p>}
        <button type="button" className="btn btn-sm btn-ghost-primary report-action-link" onClick={() => openFinding(f.id)}>{a.openFinding}</button>
      </li>;
    })}</ul>
  </Fold>;
}

// TRIAGE_BUCKETS is the order of the triage results in the diagnostics fold;
// '' holds the diagnostics no triage group classified.
const TRIAGE_BUCKETS = ['attention', 'refuted', 'harmless', ''] as const;

function Diagnostics({ report, sections, openFinding }: { report: AnalysisReport; sections: Sections; openFinding: (id: string) => void }) {
  const byID = new Map<string, Observation>(report.observations.map(o => [o.id, o]));
  const staticIDs = sections.staticAnalysis.languages.flatMap(language => language.tools.flatMap(tool => tool.findings));
  const severity = severityOf(report.findings, staticIDs);
  // merged is the rule groups across languages of the diagnostics keep accepts.
  const merged = (keep: (id: string) => boolean = () => true) => {
    const groups = new Map<string, RuleGroup>();
    for (const language of regularStaticLanguages(sections)) {
      const tools = language.tools.map(tool => ({ ...tool, observations: tool.observations.filter(keep) }));
      for (const g of ruleGroups(tools, byID, severity)) {
        const key = g.analyzer + '\u0000' + g.rule;
        const known = groups.get(key);
        if (!known) { groups.set(key, { ...g, primary: [...g.primary], secondary: [...g.secondary], observations: [...g.observations] }); continue; }
        known.count += g.count;
        known.primary.push(...g.primary);
        known.secondary.push(...g.secondary);
        known.observations.push(...g.observations);
      }
    }
    return [...groups.values()];
  };
  // pathSplit says how many diagnostics of the rule groups are on paths that
  // are not shipped code (the observations' stored path class, builder 23);
  // nothing when none is.
  const pathSplit = (groups: RuleGroup[]) => {
    const ids = groups.flatMap(g => g.observations);
    const notShipped = ids.filter(id => byID.get(id)?.pathClass).length;
    return notShipped === 0 ? null : <p className="report-diag-paths">{a.diagnosticPaths(notShipped, ids.length - notShipped)}</p>;
  };
  const rows = merged();
  if (rows.length === 0) return null;
  const total = rows.reduce((sum, g) => sum + g.count, 0);
  const tools = new Set(rows.map(g => g.analyzer));
  const unplaced = rows.some(g => [...g.primary, ...g.secondary].includes('—'));
  const triage = sections.codeReview.triage;
  if (!triage) {
    return <Fold id="report-tool-diagnostics" title={a.diagnostics(total, rows.length, tools.size)}>
      <p>{a.diagnosticsNote}</p>
      {unplaced && <p>{a.diagnosticsUnplaced}</p>}
      {pathSplit(rows)}
      <DiagnosticRows rows={rows} triage={null} report={report} openFinding={openFinding} />
    </Fold>;
  }
  const bucket = new Map<string, string>(triage.groups.flatMap(g => g.observations.map(id => [id, g.bucket] as [string, string])));
  // What was decided (problem or harmless) apart from what the model left unclear.
  const answered = (unclear: boolean) => triage.groups.filter(g => (g.classification === 'unclear') === unclear).reduce((n, g) => n + g.observations.length, 0);
  return <Fold id="report-tool-diagnostics" title={a.diagnosticsTriaged(total, answered(false), answered(true), rows.length, tools.size)}>
    <p>{a.diagnosticsTriageNote}</p>
    {unplaced && <p>{a.diagnosticsUnplaced}</p>}
    {pathSplit(rows)}
    {TRIAGE_BUCKETS.map(b => {
      const groups = merged(id => (bucket.get(id) ?? '') === b);
      if (groups.length === 0) return null;
      const name = b || 'not_triaged';
      const n = groups.reduce((sum, g) => sum + g.count, 0);
      return <section key={name} className="report-diag-bucket" data-bucket={name}>
        <h6>{a.diagnosticBucket[name](n)}</h6>
        <p><small>{a.diagnosticBucketNote[name]}{b === '' && triage.interpreted > 0 ? ' ' + a.diagnosticInterpreted(triage.interpreted) : ''}</small></p>
        {pathSplit(groups)}
        <DiagnosticRows rows={groups} triage={triage} report={report} openFinding={openFinding} />
      </section>;
    })}
  </Fold>;
}

// DiagnosticRows are the rule rows of the fold, each with the triage results
// of its diagnostics when the run triaged them.
function DiagnosticRows({ rows, triage, report, openFinding }: {
  rows: RuleGroup[]; triage: DiagnosticTriage | null; report: AnalysisReport; openFinding: (id: string) => void;
}) {
  const findings = new Set(report.findings.map(f => f.id));
  return <div className="report-diag-groups">{rows.map(g => {
    const places = [...g.primary, ...g.secondary].map(place => place === '—' ? a.noPlace : place);
    const description = diagnosticDescription(g.analyzer, g.rule, g.message);
    const notes = triage ? triage.groups.filter(x => x.observations.some(id => g.observations.includes(id))) : [];
    return <details key={g.analyzer + g.rule} className="report-diag-group">
      <summary>
        <span className="report-diag-name"><code>{g.analyzer}</code> <code>{g.rule}</code></span>
        <span className="report-diag-count">{a.diagnosticCount(g.count)}</span>
        {g.severity && <span className="report-diag-severity">{triage ? a.defaultSeverity(label(t.severity, g.severity)) : label(t.severity, g.severity)}</span>}
        {description && <span className="report-diag-description">{description}</span>}
      </summary>
      {notes.length > 0 && <ul className="report-diag-notes">{notes.map(x => <li key={x.task + x.id} data-classification={x.classification} data-bucket={x.bucket}>
        <strong>{x.bucket === 'refuted' ? a.triageRefuted : a.triageClassification[x.classification]}</strong>{x.reason && ' ' + x.reason}
        {x.locations.map((l, i) => <span key={i}> <code className="report-path-text">{sourceLocation(l.path, l.start, l.end)}</code></span>)}
        {x.finding && findings.has(x.finding) && <> <button type="button" className="report-plain-action" onClick={() => openFinding(x.finding!)}>{a.openFinding}</button></>}
      </li>)}</ul>}
      <ul>{places.slice(0, DIAGNOSTIC_PLACES).map((place, i) => <li key={i}><code className="report-path-text">{place}</code></li>)}</ul>
      {places.length > DIAGNOSTIC_PLACES && <p><small>{a.diagnosticMore(places.length - DIAGNOSTIC_PLACES)}</small></p>}
    </details>;
  })}</div>;
}

// openingLead words the lead of the opening; the count is the cards shown. A graded opening
// (builder 36 on) lists the default list's most severe results of every area.
function openingLead(plan: ActionPlan, graded: boolean, coverage: CheckCoverage): string {
  if (graded && plan.opening.lead === 'actions') return plan.actions.length > 0 ? a.leadFirst(plan.actions.length) : a.allJudged(plan.judged);
  if (graded && plan.opening.lead === 'none_found') return noneText(coverage, a.noneFirst, a.noneFirstPartial);
  switch (plan.opening.lead) {
    case 'actions': return plan.actions.length > 0 ? a.lead(plan.actions.length) : a.allJudged(plan.judged);
    case 'none_found': return t.codeReading.none;
    case 'no_review_evidence': return t.codeReading.noEvidence;
    case 'not_assessed': return a.notAssessed;
  }
  return plan.opening.lead;
}

// openingNoteText words one note or coverage item of the opening, as the
// exports do (internal/report/render_actions.go openingNoteText).
function openingNoteText(n: OpeningNote, plan: ActionPlan): string | null {
  switch (n.code) {
    case 'actions_partial': return a.leadPartial;
    case 'model_not_requested': return a.openingModel.not_requested;
    case 'model_not_performed': return a.openingModel.not_performed;
    // A revision of an earlier builder keeps the screen's earlier sentence.
    case 'model_partial': return plan.stored ? a.openingModel.partial : a.modelPartial;
    // A stored reason reads as the exports read it; the earlier screen added
    // what to do about it.
    case 'review_reason': return n.reason ? (plan.stored ? codeText(n.reason) : reasonWithHint(n.reason)) ?? n.reason : null;
    // The earlier screen named the primary files only.
    case 'review_scope': return n.scope ? t.sections.summary.reviewScope(n.scope.primary, n.scope.primarySent) +
      (plan.stored && n.scope.secondary > 0 ? ' ' + t.sections.summary.reviewScopeSecondary(n.scope.secondary, n.scope.secondarySent) : '') : null;
    case 'none_partial': return a.nonePartial;
    case 'none_not_a_proof': return a.noneNotAProof;
    case 'not_assessed': return a.notAssessed;
    // The lists below may be shorter than stored when a person has judged
    // some of their findings since publication.
    case 'others_candidates': return plan.candidates.length > 0 ? a.othersCandidates(plan.candidates.length) : null;
    case 'others_secondary': return plan.secondary.length > 0 ? a.othersSecondary(plan.secondary.length) : null;
    case 'others_mismatch': return a.othersMismatch(plan.mismatches.length);
    case 'notices_only': return a.noticesOnly;
    case 'actions_info': return a.infoBelow(n.count ?? 0);
  }
  // The coverage line's overview attention codes.
  return (t.sections.attentionText[n.code] ?? (() => n.code))(n.count ?? 0);
}

// The line under the verdict that says what was not analysed.
export function ReportCoverageNote({ plan, openCoverage }: { plan: ActionPlan; openCoverage: () => void }) {
  const sentences = plan.opening.coverage.map(n => openingNoteText(n, plan)).filter((x): x is string => !!x);
  if (sentences.length === 0) return null;
  // One visible line (the lead, the count and the first sentence) that opens to the whole text; the
  // link to the scope and state table stays beside it.
  return <div className="report-coverage-note" role="note" data-opening={plan.stored ? 'stored' : 'derived'}>
    <details>
      <summary><strong>{a.coverageLead}</strong> <span className="rcn-count">{a.coverageCount(sentences.length)}</span> <span className="rcn-first">{sentences[0]}</span></summary>
      <p>{sentences.join(' ')}</p>
    </details>
    <button type="button" className="report-plain-action" onClick={openCoverage}>{a.coverageLink}</button>
  </div>;
}

// ReportActions is the opening of the overview: what to fix and why, then the
// documents that disagree with the code, then what still needs checking. It
// shows the opening the builder stored (plan.stored) or, for a revision of an
// earlier builder, the one derived here; data-opening says which.
export function ReportActions({ report, sections, plan, openFinding, openComparison, openSection, sectionKeys }: {
  report: AnalysisReport; sections: Sections; plan: ActionPlan; sectionKeys: readonly string[];
  openFinding: (id: string) => void; openComparison: (index: number) => void; openSection: (key: string) => void;
}) {
  const included = report.includesCode !== false;
  const { actions, candidates, secondary, mismatches } = plan;
  const graded = report.areas !== undefined;
  const lead = openingLead(plan, graded, analysisCoverage(report.aiReview, sections));
  const aiItems = new Set(sections.codeReview.findings);
  const paragraphs: string[] = [];
  let codeFree = !included;
  for (const n of plan.opening.notes) {
    if (n.code === 'notices_only' && codeFree) {
      paragraphs.push(a.leadCodeFree);
      codeFree = false;
    }
    const text = openingNoteText(n, plan);
    if (text) paragraphs.push(text);
  }
  if (codeFree) paragraphs.push(a.leadCodeFree);
  const notices = plan.opening.notices;
  return <section className="report-actions" aria-labelledby="report-actions-heading" data-opening={plan.stored ? 'stored' : 'derived'}>
    <div className="report-group" data-tone="action">
      <header className="report-group-title">
        <span className="report-group-mark"><ReportIcon name="alert" /></span>
        <h6 id="report-actions-heading">{a.heading}</h6>
      </header>
      <p className="report-actions-lead">{lead}</p>
      {paragraphs.filter(Boolean).map((text, i) => <p key={i} className="report-actions-note">{text}</p>)}
      {(actions.length > 0 || notices.length > 0) && <ol className="report-ranked-actions">
        {actions.map(f => <li key={f.id}><ActionCard f={f} included={included} openFinding={openFinding} tool={graded && !aiItems.has(f.id)} /></li>)}
        {notices.map(x => <li key={x.code}>
        {sectionKeys.includes(x.section) ?
          <button type="button" className="report-plain-action" onClick={() => openSection(x.section)}>{t.sections.attentionText[x.code](x.count)}</button> :
          t.sections.attentionText[x.code](x.count)}
      </li>)}
      </ol>}
    </div>
    {mismatches.length > 0 && <div className="report-group" data-tone="pending">
      <header className="report-group-title">
        <span className="report-group-mark"><ReportIcon name="file" /></span>
        <h6>{a.mismatchHeading}</h6>
      </header>
      <p className="report-actions-lead">{a.mismatchLead(mismatches.length)}</p>
      {mismatches.slice(0, MISMATCH_SHOWN).map(row => <MismatchCard key={row.index} {...row} sections={sections} included={included} openComparison={openComparison} />)}
      {mismatches.length > MISMATCH_SHOWN && <Fold title={a.mismatchMore(mismatches.length - MISMATCH_SHOWN)}>
        {mismatches.slice(MISMATCH_SHOWN).map(row => <MismatchCard key={row.index} {...row} sections={sections} included={included} openComparison={openComparison} />)}
      </Fold>}
    </div>}
    <CandidateList title={a.candidates(candidates.length)} note={a.candidatesNote} findings={candidates} included={included} openFinding={openFinding} />
    <CandidateList title={a.secondary(secondary.length) + (secondary.some(findingNotShipped) ? a.secondaryNotShipped(secondary.filter(findingNotShipped).length) : '') +
      (secondary.some(findingHypothesisNotShipped) ? a.secondaryHypotheses(secondary.filter(findingHypothesisNotShipped).length) : '')} note={a.secondaryNote} findings={secondary} included={included} openFinding={openFinding} />
    {(!graded || sections.codeReview.triage && aiReviewRan(report)) && <Diagnostics report={report} sections={sections} openFinding={openFinding} />}
  </section>;
}
