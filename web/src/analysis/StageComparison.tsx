import { formatInstant, label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import type { ReportHistory } from '../ReportParts';
import { StageState } from './context';

const c = t.comparison;

// The stage states of the analysis this one is compared with beside this one's. The comparison pairs
// them only when both are staged analyses.
export function StageComparison({ history }: { history: ReportHistory }) {
  if (history.load.state !== 'ready') return null;
  const { baseline, stages } = history.load.value;
  if (!baseline || stages.length === 0) return null;
  const state = (status: string | null) => status === null ? '—' : <StageState status={status} />;
  return <section aria-labelledby="analysis-stage-comparison">
    <h6 id="analysis-stage-comparison">{c.stages}</h6>
    <div className="an-compare"><table>
      <thead><tr><th scope="col">{c.stage}</th><th scope="col">{c.before}<small>{formatInstant(baseline.createdAt)}</small></th><th scope="col">{c.now}</th></tr></thead>
      <tbody>{stages.map(s => {
        const changed = s.baseline !== s.current;
        return <tr key={s.id} data-changed={changed || undefined}>
          <th scope="row">{label(t.stages, s.id)}</th>
          <td>{state(s.baseline)}</td>
          <td>{state(s.current)}{changed && <small> {c.changed}</small>}</td>
        </tr>;
      })}</tbody>
    </table></div>
  </section>;
}
