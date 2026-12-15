import type { Task } from './analysisReport';
import type { Sections, StaticTool } from './parseReportSections';
import { regularStaticLanguages } from './reportGroups';
import { reportKo } from './locales/report-ko';

// How far a check ran, read from its tasks' recorded statuses and, for an analyzer task, whether
// its result reached the report (internal/report checkCoverage). A "none found" sentence stands
// for a tool result: every task completed says it as is, some says it of the checked part, and
// none says the state of the check instead.
export type CheckCoverage = 'all' | 'some' | 'running' | 'failed' | 'cancelled' | 'unsupported' | 'not_run';

type Outcome = { status: string; accepted: boolean };

export function checkCoverage(outcomes: Outcome[]): CheckCoverage {
  let done = 0, running = false, failed = false, cancelled = false, unsupported = false;
  for (const o of outcomes) {
    switch (o.status) {
      case 'succeeded': if (o.accepted) done++; else failed = true; break;
      case 'queued': case 'blocked': case 'running': running = true; break;
      case 'failed': case 'timed_out': case 'budget_exhausted': failed = true; break;
      case 'cancelled': cancelled = true; break;
      case 'unsupported': unsupported = true; break;
    }
  }
  if (outcomes.length > 0 && done === outcomes.length) return 'all';
  if (done > 0) return 'some';
  if (running) return 'running';
  if (failed) return 'failed';
  if (cancelled) return 'cancelled';
  if (unsupported) return 'unsupported';
  return 'not_run';
}

export const toolOutcomes = (tools: Pick<StaticTool, 'status' | 'result'>[]): Outcome[] =>
  tools.map(tool => ({ status: tool.status, accepted: tool.result === 'accepted' }));

// The outcomes of the tasks keys: the analyzer row of a key when the report has one, else the task row.
function keyOutcomes(tasks: Task[], sections: Pick<Sections, 'staticAnalysis'>, keys: string[]): Outcome[] {
  const tools = new Map(sections.staticAnalysis.languages.flatMap(lang => lang.tools).map(tool => [tool.task, tool]));
  return keys.map(key => {
    const tool = tools.get(key);
    return tool ? toolOutcomes([tool])[0]! : { status: tasks.find(x => x.key === key)?.status ?? '', accepted: true };
  });
}

export const secretsCoverage = (tasks: Task[], sections: Pick<Sections, 'staticAnalysis' | 'secrets'>) =>
  checkCoverage(keyOutcomes(tasks, sections, sections.secrets.tasks));

export const staticCoverage = (sections: Pick<Sections, 'staticAnalysis' | 'metrics' | 'secrets'>) =>
  checkCoverage(toolOutcomes(regularStaticLanguages(sections).flatMap(lang => lang.tools)));

// How far the run's analysis ran: every analyzer task and, when requested, the AI code review.
export function analysisCoverage(aiReview: string, sections: Pick<Sections, 'staticAnalysis'>): CheckCoverage {
  const tools = sections.staticAnalysis.languages.flatMap(lang => lang.tools);
  const c = checkCoverage(toolOutcomes(tools));
  switch (aiReview) {
    case 'performed': return tools.length === 0 ? 'all' : c === 'all' ? 'all' : 'some';
    case 'partial': return 'some';
    case 'not_performed': return c === 'all' ? 'some' : c;
  }
  return c;
}

// noneText words a "none found" sentence by how far its check ran.
export function noneText(coverage: CheckCoverage, all: string, partial: string): string {
  if (coverage === 'all') return all;
  if (coverage === 'some') return partial;
  return reportKo.sections.check[coverage];
}
