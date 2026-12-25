// Markdown and HTML are the summary view unless detail is 'full'
// (docs/REPORT.md#내보내기-상세도); JSON is always complete.
export function reportURL(
  id: string,
  format: string,
  includeCode: boolean,
  revision?: number,
  detail?: 'full',
) {
  const params = new URLSearchParams({
    format,
    include_code: String(includeCode),
  });
  if (revision !== undefined) params.set('revision', String(revision));
  if (detail) params.set('detail', detail);
  return (
    '/api/v1/runs/' + encodeURIComponent(id) + '/report?' + params.toString()
  );
}

// A saved output or screen of a staged run's command (report.analysis.commands[].output, screen).
export const analysisFileURL = (runID: string, artifactID: string) =>
  `/api/v1/runs/${encodeURIComponent(runID)}/analysis-files/${encodeURIComponent(artifactID)}`;
