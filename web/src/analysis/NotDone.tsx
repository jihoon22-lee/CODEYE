import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { GapResults, RepositorySettingsNote } from '../ReportSections';
import { stageTitle, useAnalysis } from './context';
import type { NotDonePart } from './model';
import { toolSections } from './toolSections';

const n = t.notDone;
const KINDS = ['stage', 'blocker', 'check'];

// Why something was not done and what would let it be done, side by side with its name.
export function ReasonLines({ reason, unblock }: { reason?: string; unblock?: string }) {
  return <dl className="an-why">
    {reason && <div><dt>{t.first.reason}</dt><dd>{reason}</dd></div>}
    {unblock && <div><dt>{t.first.unblock}</dt><dd>{unblock}</dd></div>}
  </dl>;
}

// What was not done: the unfinished stages, what stopped the build or the app, the checks nobody
// could try, then the stages that do not apply and the parts of the tool results that are missing.
export function NotDone() {
  const { analysis, report, openStage } = useAnalysis();
  const r = analysis.results.not_done;
  const groups = [...KINDS, ...new Set(r.parts.map(x => x.kind).filter(k => !KINDS.includes(k)))];
  const sections = report.sections && toolSections(report.sections);
  const row = (x: NotDonePart, i: number) => <li key={x.stage + (x.id ?? '') + i} className="an-part">
    <p className="an-part-head"><button type="button" className="linklike" onClick={() => openStage(x.stage)}>{stageTitle(x.stage)}</button>{x.title && <b>{x.title}</b>}</p>
    {x.reason || x.unblock ? <ReasonLines reason={x.reason} unblock={x.unblock} /> : <p className="small">{n.noReason}</p>}
  </li>;
  return <>
    {r.parts.length === 0 && <p className="an-empty">{n.none}</p>}
    {groups.map(kind => {
      const parts = r.parts.filter(x => x.kind === kind);
      return parts.length > 0 && <section key={kind} data-not-done={kind}>
        <h6>{Object.hasOwn(n, kind) ? n[kind as 'stage'] : n.other}</h6>
        <ul className="an-parts">{parts.map(row)}</ul>
      </section>;
    })}
    {r.notApplicable.length > 0 && <section data-not-done="not_applicable">
      <h6>{n.notApplicable}</h6>
      <ul className="an-parts">{r.notApplicable.map(id => <li key={id} className="an-part">
        <p className="an-part-head"><button type="button" className="linklike" onClick={() => openStage(id)}>{label(t.stages, id)}</button></p>
        <ReasonLines reason={analysis.stages.find(s => s.id === id)?.reason} />
      </li>)}</ul>
    </section>}
    {sections && sections.gaps.length > 0 && <details className="an-fold" id="analysis-tool-gaps"><summary>{n.gaps}</summary>
      {/* Without the stored gap count: it counts the gaps of every section, not only these. */}
      <GapResults report={{ ...report, areas: undefined }} sections={sections} /></details>}
    {report.repositorySettings && !['absent', 'not_recorded'].includes(report.repositorySettings.state) && <RepositorySettingsNote settings={report.repositorySettings} />}
  </>;
}
