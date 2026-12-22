import { useEffect, useState } from 'react';
import { LoadError, Skeleton } from './LoadState';
import type { Api, RunListItem, RunTrigger } from './api';
import { describeError, formatInstant, isKnownRunStatus, runStatusLabel, shorten, type ErrorText } from './format';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko } from './locales/ko';
import { ErrorNote } from './RunPanel';
import { HelpLink } from './HelpLink';

const t = ko.runHistory;

// A run's start, as stored: a person, a schedule, a pull request or a repository webhook.
function triggerText(run: RunListItem): string {
  const trigger: RunTrigger = run.trigger;
  if (run.pull_request !== null) return t.pullRequest(run.pull_request);
  if (trigger.kind === 'manual') return ko.runs.triggerManual;
  if (trigger.kind === 'github_webhook') return ko.runs.triggerGitHubWebhook;
  if (trigger.kind === 'schedule' && trigger.scheduled_for) return ko.runs.triggerSchedule(formatInstant(trigger.scheduled_for));
  return ko.runs.triggerUnknown(shorten(trigger.kind, 40));
}

function verdictText(verdict: string | null): string {
  if (verdict === null) return t.notYet;
  return Object.hasOwn(ko.runs.verdictLabels, verdict) ? ko.runs.verdictLabels[verdict]! : ko.runs.statusUnknown;
}

// The kind of analysis by the name it is chosen with; one this screen does not know as it came.
const profileText = (profile: string): string =>
  Object.hasOwn(analysisStagesKo.choice.names, profile) ? analysisStagesKo.choice.names[profile]! : shorten(profile, 40);

type Page = { items: RunListItem[]; next: string | null; loading: boolean; error: ErrorText | null };

function useRunPages(api: Api, projectId: string, reloads: number) {
  const [page, setPage] = useState<Page>({ items: [], next: null, loading: true, error: null });
  useEffect(() => {
    const controller = new AbortController();
    setPage({ items: [], next: null, loading: true, error: null });
    api.listProjectRuns(projectId, null, controller.signal).then(
      r => setPage({ items: r.items, next: r.next_cursor, loading: false, error: null }),
      e => { if (!controller.signal.aborted) setPage(p => ({ ...p, loading: false, error: describeError(e) })); },
    );
    return () => controller.abort();
  }, [api, projectId, reloads]);
  async function more() {
    if (!page.next || page.loading) return;
    setPage(p => ({ ...p, loading: true }));
    try {
      const r = await api.listProjectRuns(projectId, page.next);
      setPage(p => ({ items: [...p.items, ...r.items.filter(x => !p.items.some(y => y.id === x.id))], next: r.next_cursor, loading: false, error: null }));
    } catch (e) {
      setPage(p => ({ ...p, loading: false, error: describeError(e) }));
    }
  }
  return { page, more };
}

// The project's runs, newest first. Each row opens the run and its report at its own address.
export function RunHistory({ api, projectId, openRunId, href }: { api: Api; projectId: string; openRunId: string | null; href: (runId: string) => string }) {
  const [reloads, setReloads] = useState(0);
  const { page, more } = useRunPages(api, projectId, reloads);
  const c = t.columns;
  return <section className="panel run-history" aria-labelledby="run-history-title">
    {/* What the list holds and how to compare is in the guide behind the help link. */}
    <div className="page-head"><h2 id="run-history-title">{t.title}</h2><HelpLink href={ko.help.runs} /></div>
    {page.error && <LoadError error={page.error} prefix={t.loadFailed} onRetry={() => setReloads(n => n + 1)} retryLabel={t.reload} />}
    <div aria-live="polite" aria-busy={page.loading}>
      {page.loading && page.items.length === 0 ? <Skeleton label={t.loading} live={false} /> : page.items.length === 0 && !page.error ? <p className="small">{t.empty}</p> : null}
    </div>
    <ol className="plain run-history-list">
      {page.items.map(run => <li key={run.id} className="run-history-item" aria-current={run.id === openRunId ? 'true' : undefined}>
        <div className="run-history-head">
          <span className={`badge ${isKnownRunStatus(run.status) ? `s-${run.status}` : 's-unknown'}`}><span className="visually-hidden">{c.status} </span>
            <span aria-hidden="true">{isKnownRunStatus(run.status) ? ko.runStatusIcons[run.status] : ko.runStatusUnknownIcon}</span> {runStatusLabel(run.status)}</span>
          <a className="button-link small-button" href={href(run.id)}>{run.has_report ? t.openReport : t.open}<span className="visually-hidden"> · {formatInstant(run.created_at)}</span></a>
        </div>
        <dl className="run-history-facts">
          <div><dt>{c.requested}</dt><dd>{formatInstant(run.created_at)}{run.id === openRunId && <small> · {t.current}</small>}</dd></div>
          {run.profile !== null && <div><dt>{analysisStagesKo.choice.label}</dt><dd>{profileText(run.profile)}</dd></div>}
          <div><dt>{c.trigger}</dt><dd>{triggerText(run)}</dd></div>
          <div><dt>{c.duration}</dt><dd>{run.duration_seconds === null ? t.notYet : t.duration(run.duration_seconds)}</dd></div>
          <div><dt>{c.verdict}</dt><dd>{run.has_report ? verdictText(run.quality_verdict) : t.noReport}</dd></div>
          <div><dt>{c.source}</dt><dd>{run.source_revision === null ? (run.status === 'skipped' ? t.notAnalysed : t.notYet) : <code title={run.source_revision}>{run.source_revision.slice(0, 12)}</code>}</dd></div>
          {run.basis_run_id && <div><dt>{t.basis}</dt><dd><a href={href(run.basis_run_id)}>{t.openBasis}</a></dd></div>}
        </dl>
      </li>)}
    </ol>
    {page.next && <div className="actions"><button type="button" onClick={() => void more()} disabled={page.loading}>{t.more}</button></div>}
  </section>;
}

// The comparison base of the open run's report: the server's default, or another run of the
// project that has a report (the first page of the run list). The choice lives in the address.
export function BaselinePicker({ api, projectId, runId, baseline, onChange }: {
  api: Api; projectId: string; runId: string; baseline: string | null; onChange: (baseline: string | null) => void;
}) {
  const [runs, setRuns] = useState<RunListItem[] | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    api.listProjectRuns(projectId, null, controller.signal).then(r => setRuns(r.items), () => { if (!controller.signal.aborted) setRuns([]); });
    return () => controller.abort();
  }, [api, projectId]);
  const choices = (runs ?? []).filter(r => r.has_report && r.id !== runId);
  // Nothing to choose from: the comparison keeps its default and no control is shown.
  if (runs === null || (choices.length === 0 && baseline === null)) return null;
  return <div className="field baseline-picker">
    <label>{t.baselineLabel}
      <select value={baseline ?? ''} onChange={e => onChange(e.target.value === '' ? null : e.target.value)}>
        <option value="">{t.baselineAuto}</option>
        {choices.map(r => <option key={r.id} value={r.id}>{t.baselineOption(formatInstant(r.created_at), runStatusLabel(r.status))}</option>)}
        {baseline !== null && !choices.some(r => r.id === baseline) && <option value={baseline}>{t.baselineFromLink}</option>}
      </select>
    </label>
    <small className="small">{t.baselineHelp}</small>
  </div>;
}
