import { useEffect, useState } from 'react';
import { describeError, formatInstant, label, type ErrorText } from '../format';
import { ErrorNote } from '../HistoryView';
import { Skeleton } from '../LoadState';
import { analysisKo as t } from '../locales/analysis-ko';
import type { ReportHistory } from '../ReportParts';
import { StageState, useAnalysis } from './context';
import type { StageState as State } from './model';

const c = t.comparison;
type Load = { state: 'loading' } | { state: 'failed'; error: ErrorText } | { state: 'ready'; stages: State[] | null };

// The stage states of the analysis this one is compared with, read from its own stored report,
// beside this one's. An analysis of the earlier form has no stages: only the tool results compare.
export function StageComparison({ history }: { history: ReportHistory }) {
  const { analysis } = useAnalysis();
  const [load, setLoad] = useState<Load>({ state: 'loading' });
  const [asked, setAsked] = useState(0);
  const baseline = history.load.state === 'ready' ? history.load.value.baseline : null;
  const runID = baseline?.runID, revision = baseline?.revision;
  useEffect(() => {
    if (!runID || !revision) return;
    const controller = new AbortController();
    setLoad({ state: 'loading' });
    history.api.getStageStates(runID, revision, controller.signal).then(
      stages => setLoad({ state: 'ready', stages }),
      error => { if (!controller.signal.aborted) setLoad({ state: 'failed', error: describeError(error) }); });
    return () => controller.abort();
  }, [history.api, runID, revision, asked]);
  if (history.load.state !== 'ready') return null;
  if (!baseline) return <p className="an-empty">{c.none}</p>;
  if (load.state === 'loading') return <Skeleton label={c.loading} shape="block" count={1} />;
  if (load.state === 'failed') return <><ErrorNote error={{ ...load.error, message: `${c.failed} ${load.error.message}` }} />
    <button type="button" onClick={() => setAsked(asked + 1)}>{t.command.retry}</button></>;
  if (!load.stages) return <p className="notice" role="note" data-old-form>{c.oldForm}</p>;
  const before = new Map(load.stages.map(s => [s.id, s]));
  return <section aria-labelledby="analysis-stage-comparison">
    <h6 id="analysis-stage-comparison">{c.stages}</h6>
    <div className="an-compare"><table>
      <thead><tr><th scope="col">{c.stage}</th><th scope="col">{c.before}<small>{formatInstant(baseline.createdAt)}</small></th><th scope="col">{c.now}</th></tr></thead>
      <tbody>{analysis.stages.map(s => {
        const old = before.get(s.id);
        const changed = old?.status !== s.status;
        return <tr key={s.id} data-changed={changed || undefined}>
          <th scope="row">{label(t.stages, s.id)}</th>
          <td>{old ? <StageState status={old.status} /> : '—'}</td>
          <td><StageState status={s.status} />{changed && <small> {c.changed}</small>}</td>
        </tr>;
      })}</tbody>
    </table></div>
  </section>;
}
