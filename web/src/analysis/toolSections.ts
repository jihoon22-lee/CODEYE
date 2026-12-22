import type { Sections } from '../parseReportSections';

// The tool results of a staged report without the stages' own tasks: a stage is work of the
// analysis, not a tool, so it is neither a tool that gave no result nor a gap in the tool results.
// Only the gaps of the tool sections are left; what the stages left undone is analysis.results.not_done.
const TOOL_GAPS = new Set(['static_analysis', 'metrics', 'secrets']);
const stageTask = (task: string | null) => task !== null && task.startsWith('stage.');

export function toolSections(sections: Sections): Sections {
  return {
    ...sections,
    staticAnalysis: {
      ...sections.staticAnalysis,
      languages: sections.staticAnalysis.languages.map(l => ({ ...l, tools: l.tools.filter(tool => !stageTask(tool.task)) })).filter(l => l.tools.length > 0),
    },
    gaps: sections.gaps.filter(g => TOOL_GAPS.has(g.section) && !stageTask(g.subject)),
  };
}
