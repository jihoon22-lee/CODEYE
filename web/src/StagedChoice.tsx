import type { AnalysisChoices, Setup, SetupAvailableKey } from './api';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { unavailableReason } from './quickStart';
import { formatRoute } from './router';

const k = analysisStagesKo.choice;

// What a staged analysis started now would leave undone, from the project's analysis choices and
// from what the service offers this user. off: the service does not offer it, project: the
// project's own choice leaves it out, null: nothing is in the way.
type Off = 'off' | 'project' | null;
export function stagedLimits(analysis: AnalysisChoices | null, setup: Setup | null): { code: Off; model: Off } {
  const of = (key: SetupAvailableKey, chosen: boolean | undefined): Off => (unavailableReason(setup, key) !== null ? 'off' : chosen === false ? 'project' : null);
  return { code: of('build_scripts', analysis?.run_build_scripts), model: of('model_review', analysis?.send_source_to_model) };
}

// One line on what the staged analysis does and how long it takes, then what it could not do as
// things stand and where to change that. pullRequest: the run looks only at what a pull request changes.
// turnOn: the form itself holds the project's choice.
export function StagedNote({ id, analysis, setup, projectId, canManage = false, isAdmin = false, pullRequest = false, turnOn }: {
  id?: string; analysis: AnalysisChoices | null; setup: Setup | null; projectId?: string; canManage?: boolean; isAdmin?: boolean; pullRequest?: boolean; turnOn?: (key: keyof AnalysisChoices) => void;
}) {
  const limits = stagedLimits(analysis, setup);
  const where = (key: keyof AnalysisChoices, off: Off, available: SetupAvailableKey) => {
    if (off === 'off') return <>{unavailableReason(setup, available)}. {isAdmin
      ? <a href={formatRoute({ view: 'admin', tab: key === 'send_source_to_model' ? 'opencode' : 'service' })}>{k.openAdmin}</a> : k.askAdmin}</>;
    if (turnOn) return <button type="button" className="linklike" onClick={() => turnOn(key)}>{k.turnOn}</button>;
    if (projectId && canManage) return <a href={formatRoute({ view: 'project', projectId, tab: 'manage' })}>{k.openManage}</a>;
    return <>{k.askManager}</>;
  };
  return <div className="staged-note">
    <p id={id} className="small">{k.line}{pullRequest && <> {k.pullRequest}</>}</p>
    {limits.model !== null && <p className="notice" data-staged-off="model">{k.modelOff} {where('send_source_to_model', limits.model, 'model_review')}</p>}
    {limits.code !== null && <p className="notice" data-staged-off="code">{k.codeOff} {where('run_build_scripts', limits.code, 'build_scripts')}</p>}
  </div>;
}
