import { phaseKeys, recordedPhase } from '../analysisPhases';
import { analysisStagesKo } from '../locales/analysis-stages-ko';
import { formatInstant, label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import type { ReportHistory } from '../ReportParts';
import { StageState } from './context';

const c = t.comparison;

// The stage states of the analysis this one is compared with beside this one's. The comparison pairs
// them only when both are staged analyses.
export function StageComparison({ history, byPhase = false }: { history: ReportHistory; byPhase?: boolean }) {
  if (history.load.state !== 'ready') return null;
  const { baseline, stages, comparable, compared } = history.load.value;
  if (!baseline || stages.length === 0 || byPhase && (!comparable || compared !== 'all_results')) return null;
  const records = new Map(stages.map(s => [s.id, s]));
  const rows = byPhase ? phaseKeys.map(key => ({
    id: key, title: analysisStagesKo.phases[key], baseline: recordedPhase(id => records.get(id)?.baseline ?? undefined, key),
    current: recordedPhase(id => records.get(id)?.current ?? undefined, key),
  })) : stages.map(s => ({ ...s, title: label(t.stages, s.id) }));
  const state = (status: string | null) => status === null ? '—' : <StageState status={status} />;
  return <section aria-labelledby="analysis-stage-comparison">
    <h6 id="analysis-stage-comparison">{c.stages}</h6>
    <div className="an-compare"><table>
      <thead><tr><th scope="col">{c.stage}</th><th scope="col">{c.before}<small>{formatInstant(baseline.createdAt)}</small></th><th scope="col">{c.now}</th></tr></thead>
      <tbody>{rows.map(s => {
        const changed = s.baseline !== s.current;
        return <tr key={s.id} data-changed={changed || undefined}>
          <th scope="row">{s.title}</th>
          <td>{state(s.baseline)}</td>
          <td>{state(s.current)}{changed && <small> {c.changed}</small>}</td>
        </tr>;
      })}</tbody>
    </table></div>
  </section>;
}
