// Published stage identifiers are also evidence and comparison keys.
// Keep them intact, including a mixed test record of an earlier analysis.
export const phaseRecords = {
  understanding: ['environment', 'documents'],
  preparation: ['build', 'static_analysis'],
  structure: ['structure'],
  analysis: ['checklist', 'code_review', 'conformance', 'recheck'],
  qa: ['test', 'app', 'load'],
  report: ['summary'],
} as const;
export type PhaseKey = keyof typeof phaseRecords;
export const phaseKeys = Object.keys(phaseRecords) as PhaseKey[];

export function recordedPhase(status: (id: string) => string | undefined, key: PhaseKey): string | null {
  const results = new Set(phaseRecords[key].map(status));
  if ([...results].some(v => !v || !['done', 'not_done', 'partial', 'not_applicable'].includes(v))) return null;
  results.delete('not_applicable');
  if (results.size > 1) return 'partial';
  return results.values().next().value ?? 'not_applicable';
}
