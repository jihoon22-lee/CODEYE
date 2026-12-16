import { modelInputSent, type AnalysisReport, type Finding } from './analysisReport';
import type { Opening, OpeningNote, Sections } from './parseReportSections';
import { duplicateReadingFindings, overviewFacts, secondaryReviewFinding, sevRank, validationClass } from './reportGroups';
import { reasonWithHint } from './reasonHints';

// What a reader acts on first. From builder 29 the report builder decides it
// once and stores it (overview.opening, internal/report/overview_opening.go);
// the screen shows that model as the Markdown and HTML exports do, and only
// takes out the findings a person has judged since publication. A revision of
// an earlier builder has no stored model: derivedOpening decides it here from
// the stored report the way the screen did before the model was stored.
const PUBLISHED_HIDDEN = new Set(['accepted_risk', 'false_positive', 'suppressed', 'fixed_by_user']);

export const MISMATCH_SHOWN = 5;
export const DIAGNOSTIC_PLACES = 25;
// Attention codes that say something was not analysed, and those that point at
// another section's result.
export const COVERAGE_ATTENTION = new Set(['required_tools_not_succeeded', 'analysis_gaps', 'review_scope_not_sent', 'review_primary_not_sent', 'model_review_not_performed',
  'repository_settings_excluded_files', 'repository_settings_suppressed_observations', 'repository_settings_unavailable']);
export const NOTICE_ATTENTION = new Set(['secrets_detected', 'environment_mismatch', 'document_conflicts', 'repository_settings_changed']);

const bySeverity = (a: Finding, b: Finding) => sevRank(b.severity) - sevRank(a.severity);
const supported = (f: Finding) => f.validation === 'supported' || f.validation === 'reproduced';

export type ActionPlan = {
  // The model shown, and whether the builder stored it (false: derived for a
  // revision of an earlier builder).
  opening: Opening;
  stored: boolean;
  // The opening's coverage line as shown (shownCoverage).
  coverage: OpeningNote[];
  actions: Finding[];
  candidates: Finding[];
  secondary: Finding[];
  mismatches: { index: number; comparison: Sections['documents']['comparisons'][number] }[];
  remainingAttention: Sections['attention'];
  remainingPriorities: Finding[];
  // Cards of the opening a person's current judgement took out.
  judged: number;
};

const note = (code: string, count: number | null = null): OpeningNote => ({ code, count, reason: null, scope: null });

// derivedOpening is the opening of a revision of a builder before 29, decided
// from the stored report as the screen did before the builder stored it:
// findings a person's current judgement hides (isDisposed) are left out while
// deciding, so judging every card decides the opening again.
export function derivedOpening(report: AnalysisReport, sections: Sections, isDisposed: (f: Finding) => boolean = () => false): Opening {
  const visible = (f: Finding) => !PUBLISHED_HIDDEN.has(f.disposition) && !isDisposed(f);
  const recorded = report.findings.filter(f => visible(f) && supported(f));
  const duplicates = duplicateReadingFindings(recorded, report.observations);
  const actionable = recorded.filter(f => !duplicates.has(f.id));
  const actions = actionable.filter(f => !secondaryReviewFinding(f))
    .sort((a, b) => bySeverity(a, b) || Number(b.validation === 'reproduced') - Number(a.validation === 'reproduced'));
  const reviewed = new Set(sections.codeReview.findings);
  const pending = report.findings.filter(f => reviewed.has(f.id) && visible(f) && (f.validation === 'inconclusive' || f.validation === 'unreviewed'));
  const pendingDuplicates = duplicateReadingFindings(pending, report.observations);
  const open = pending.filter(f => !pendingDuplicates.has(f.id));
  const candidates = open.filter(f => !secondaryReviewFinding(f)).sort(bySeverity);
  // Confirmed findings before unconfirmed ones, most severe first within.
  const secondary = [...actionable.filter(secondaryReviewFinding), ...open.filter(secondaryReviewFinding)]
    .sort((a, b) => validationClass(a) - validationClass(b) || bySeverity(a, b));
  const mismatches = sections.documents.comparisons
    .map((comparison, index) => ({ index, comparison }))
    .filter(row => row.comparison.status === 'mismatch' || row.comparison.status === 'partial')
    .sort((a, b) => Number(b.comparison.status === 'mismatch') - Number(a.comparison.status === 'mismatch'))
    .map(row => row.index);
  const assessed = (report.aiReview === 'performed' || report.aiReview === 'partial') && report.status !== 'failed' && report.status !== 'cancelled';
  const notes: OpeningNote[] = [];
  let lead: string;
  if (actions.length > 0) {
    lead = 'actions';
    if (report.aiReview === 'partial') notes.push(note('actions_partial'));
  } else if (!assessed) {
    lead = 'not_assessed';
    if (report.aiReview === 'not_requested') notes.push(note('model_not_requested'));
    else if (report.aiReview !== 'performed') notes.push(note('model_not_performed'));
    const reason = report.aiReviewReasons.find(r => reasonWithHint(r) !== null);
    if (reason && report.aiReview !== 'not_requested') notes.push({ ...note('review_reason'), reason });
  } else if (sections.codeReview.findings.length > 0 || sections.codeReview.strengths.length > 0 || sections.codeReview.roles.some(role =>
    (role.result === 'accepted' && role.key === 'review.investigate') ||
    ((role.result === 'accepted' || role.result === 'accepted_incomplete') && role.key === 'review.verify')) ||
    sections.codeReview.ledger?.modules.some(module => module.completed > 0)) {
    lead = 'none_found';
    const scope = overviewFacts(report, sections).scope;
    if (scope) notes.push({ ...note('review_scope'), scope });
    if (report.aiReview === 'partial') notes.push(note('none_partial'));
    notes.push(note('none_not_a_proof'));
  } else {
    lead = 'no_review_evidence';
    notes.push(note('not_assessed'));
  }
  if (actions.length === 0) {
    if (candidates.length > 0) notes.push(note('others_candidates', candidates.length));
    if (secondary.length > 0) notes.push(note('others_secondary', secondary.length));
    if (mismatches.length > 0) notes.push(note('others_mismatch', mismatches.length));
  }
  const notices = sections.attention.filter(x => NOTICE_ATTENTION.has(x.code));
  if (actions.length === 0 && notices.length > 0) notes.push(note('notices_only'));
  const coverage = sections.attention.filter(x => COVERAGE_ATTENTION.has(x.code)).map(x => note(x.code, x.count));
  if (report.aiReview !== 'performed' && !sections.attention.some(x => x.code === 'model_review_not_performed')) {
    coverage.push(note(report.aiReview === 'partial' ? 'model_partial' : report.aiReview === 'not_requested' ? 'model_not_requested' : 'model_not_performed'));
  }
  const shown = new Set([...actions, ...candidates, ...secondary].map(f => f.id));
  const byID = new Map(report.findings.map(f => [f.id, f]));
  const actionIDs = new Set(actions.map(f => f.id));
  const staticIDs = new Set(sections.staticAnalysis.languages.flatMap(lang => lang.tools.flatMap(tool => tool.findings)));
  const cardsIn = new Map([
    ['static_analysis', [...staticIDs].filter(id => actionIDs.has(id)).length],
    ['code_review', sections.codeReview.findings.filter(id => actionIDs.has(id)).length],
  ]);
  return {
    lead, notes, coverage, notices, mismatches,
    actions: actions.map(f => f.id), candidates: candidates.map(f => f.id), secondary: secondary.map(f => f.id),
    remainingAttention: sections.attention.filter(a => !COVERAGE_ATTENTION.has(a.code) && !NOTICE_ATTENTION.has(a.code)
      && !(a.code === 'actionable_findings' && a.count === cardsIn.get(a.section))
      && !(a.code === 'contract_differences' && a.count === mismatches.length)),
    remainingPriorities: report.priorities.filter(id => {
      const f = byID.get(id);
      return f !== undefined && !shown.has(id) && visible(f);
    }),
  };
}

// shownCoverage is the opening's coverage line as a graded revision shows it (internal/report
// shownCoverageNote): the gap count is the one stored gap count, and the notes on files not sent to
// the AI are left out when nothing was sent.
function shownCoverage(report: AnalysisReport, opening: Opening): OpeningNote[] {
  const areas = report.areas;
  if (!areas) return opening.coverage;
  return opening.coverage.flatMap(n => {
    if (n.code === 'analysis_gaps') return areas.gaps > 0 ? [{ ...n, count: areas.gaps }] : [];
    if (n.code === 'review_scope_not_sent' || n.code === 'review_primary_not_sent') return modelInputSent(report) ? [n] : [];
    return [n];
  });
}

// actionPlan is the opening with its findings. isDisposed says whether a
// person's current judgement hides a finding. A stored opening only loses such
// findings from its lists; nothing else is reordered or recounted. A revision
// of an earlier builder decides its opening without them, as before.
export function actionPlan(report: AnalysisReport, sections: Sections, isDisposed: (f: Finding) => boolean = () => false): ActionPlan {
  const stored = sections.opening !== null;
  const opening = sections.opening ?? derivedOpening(report, sections, isDisposed);
  const byID = new Map(report.findings.map(f => [f.id, f]));
  const pick = (ids: string[]) => ids.flatMap(id => {
    const f = byID.get(id);
    return f && !PUBLISHED_HIDDEN.has(f.disposition) && !isDisposed(f) ? [f] : [];
  });
  const actions = pick(opening.actions);
  return {
    opening, stored, actions,
    coverage: shownCoverage(report, opening),
    candidates: pick(opening.candidates),
    secondary: pick(opening.secondary),
    mismatches: opening.mismatches.flatMap(index => {
      const comparison = sections.documents.comparisons[index];
      return comparison ? [{ index, comparison }] : [];
    }),
    remainingAttention: opening.remainingAttention,
    remainingPriorities: pick(opening.remainingPriorities),
    judged: stored ? opening.actions.length - actions.length : 0,
  };
}

// openingActionCounts are the opening's cards and its confirmed items on
// secondary paths, as the overview's reading row counts them.
export function openingActionCounts(report: AnalysisReport, opening: Opening): { primary: number; secondary: number } {
  const confirmed = new Set(report.findings.filter(supported).map(f => f.id));
  return { primary: opening.actions.length, secondary: opening.secondary.filter(id => confirmed.has(id)).length };
}
