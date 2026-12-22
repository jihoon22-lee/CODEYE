import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { LoadError, Skeleton } from './LoadState';
import { RUN_BODY, STAGED_RUN_BODY, type Api, type CreateScheduleBody, type Project, type Schedule, type ScheduleList, type Setup } from './api';
import { describeError, formatInstant, shorten, type ErrorText } from './format';
import { newKey } from './idempotency';
import { formatRoute } from './router';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';
import { ErrorNote } from './RunPanel';
import { StagedNote } from './StagedChoice';
import { retryable } from './useRunPolling';

// Project schedules: members see them, managers (can_manage) create and delete. In an archived
// project the schedules stand still (the server takes no new or re-enabled one): they are shown
// as stopped by the archive and no form is offered.
// Every value shown comes from the schedule API; the next time is the server's.

const label = (labels: Record<string, string>, raw: string) => (Object.hasOwn(labels, raw) ? labels[raw]! : t.schedules.unknown(shorten(raw, 40)));

const k = analysisStagesKo.choice;

function browserZone(): string {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'; } catch { return 'UTC'; }
}

type Props = { api: Api; projectId: string; archived?: boolean; project?: Project; setup?: Setup | null; isAdmin?: boolean };

// project and setup tell the form what a staged analysis could not do as things stand.
export function SchedulePanel({ api, projectId, archived = false, project, setup = null, isAdmin = false }: Props) {
  const [list, setList] = useState<ScheduleList | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loads, setLoads] = useState(0);
  const reload = useCallback(() => setLoads(n => n + 1), []);
  const s = t.schedules;

  useEffect(() => {
    const controller = new AbortController();
    api.listSchedules(projectId, controller.signal).then(
      value => { setList(value); setError(null); },
      e => { if (!controller.signal.aborted) setError(describeError(e)); },
    );
    return () => controller.abort();
  }, [api, projectId, loads]);

  return <section className="panel" aria-labelledby="schedules-title">
    <h2 id="schedules-title">{s.title}</h2>
    <p className="small">{s.intro}</p>
    {error && <LoadError error={error} prefix={s.loadFailed} onRetry={reload} retryLabel={s.reload} />}
    {list === null && !error && <Skeleton label={s.loading} shape="block" count={2} />}
    {list && (list.items.length === 0
      ? <p>{s.empty}</p>
      : <ul className="plain schedules">{list.items.map(item => <ScheduleItem key={item.id} api={api} projectId={projectId} item={item} canManage={list.can_manage} archived={archived} onChanged={reload} />)}</ul>)}
    {list && !list.can_manage && <p className="small">{s.viewerNote}</p>}
    {archived && <p className="small">{s.archivedNote}</p>}
    {list?.can_manage && !archived && <ScheduleForm api={api} projectId={projectId} project={project} setup={setup} isAdmin={isAdmin} onCreated={reload} />}
  </section>;
}

function ScheduleItem({ api, projectId, item, canManage, archived, onChanged }: { api: Api; projectId: string; item: Schedule; canManage: boolean; archived: boolean; onChanged: () => void }) {
  const [step, setStep] = useState<'idle' | 'confirm' | 'sending'>('idle');
  const [error, setError] = useState<ErrorText | null>(null);
  const s = t.schedules;
  const last = item.last_occurrence;
  async function remove() {
    setStep('sending');
    setError(null);
    try {
      await api.deleteSchedule(projectId, item.id, item.version);
      onChanged();
    } catch (e) {
      // A changed version (409) or a schedule deleted elsewhere (404): show it and re-read the list.
      setError(describeError(e));
      setStep('idle');
      onChanged();
    }
  }
  return <li>
    <p><code>{item.cron}</code> · {item.timezone} · {archived && item.enabled ? s.pausedByArchive : item.enabled ? s.enabled : s.disabled}</p>
    <p className="small">{item.run && <>{Object.hasOwn(k.names, item.run.profile) ? k.names[item.run.profile] : shorten(item.run.profile, 40)} · </>}{label(s.overlapLabels, item.overlap)} · {label(s.misfireLabels, item.misfire)}
      {item.skips_unchanged !== undefined && <> · {item.skips_unchanged ? s.skipsOn(item.skip_unchanged != null) : s.skipsOff(item.skip_unchanged != null)}</>}</p>
    <p className="small">{archived ? s.archivedNoNext : item.next_run_at ? s.next(formatInstant(item.next_run_at)) : s.nextNone}</p>
    {last && <p className="small">
      {s.last(formatInstant(last.scheduled_for), label(s.states, last.state))}
      {last.reason && <> ({label(s.reasons, last.reason)})</>}
      {last.missed_from && <> {s.missedFrom(formatInstant(last.missed_from))}</>}
    </p>}
    {last?.run_status === 'skipped' && <p className="small">{s.lastSkipped}
      {last.basis_run_id && <> <a href={formatRoute({ view: 'run', projectId, runId: last.basis_run_id, baseline: null })}>{s.openBasis}</a></>}</p>}
    {last?.inputs_reason && item.skips_unchanged !== false && <p className="small">
      {s.analysedBecause(label(s.inputsReasons, last.inputs_reason.split(':')[0]!))} <code>{shorten(last.inputs_reason, 120)}</code></p>}
    {item.pending_occurrence && <p className="small">{s.pending(formatInstant(item.pending_occurrence.scheduled_for))}</p>}
    {canManage && (step === 'idle'
      ? <button type="button" onClick={() => setStep('confirm')}>{s.delete}</button>
      : <div role="group" aria-label={s.delete}>
        <p>{s.deleteConfirm(item.cron)}</p>
        <button type="button" className="danger" onClick={remove} disabled={step === 'sending'}>{step === 'sending' ? s.deleting : s.deleteYes}</button>
        <button type="button" onClick={() => setStep('idle')} disabled={step === 'sending'}>{s.deleteNo}</button>
      </div>)}
    {error && <ErrorNote error={error} />}
  </li>;
}

function ScheduleForm({ api, projectId, project, setup, isAdmin, onCreated }: { api: Api; projectId: string; project?: Project; setup: Setup | null; isAdmin: boolean; onCreated: () => void }) {
  const [cron, setCron] = useState('');
  const [timezone, setTimezone] = useState(browserZone);
  const [overlap, setOverlap] = useState('coalesce_latest');
  const [misfire, setMisfire] = useState('latest_once');
  // '' leaves the choice to the service default; 'true' and 'false' are the schedule's own.
  const [skipChoice, setSkipChoice] = useState('');
  const [profile, setProfile] = useState<CreateScheduleBody['run']['profile']>(RUN_BODY.profile);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  const [done, setDone] = useState(false);
  // The last attempt may have been stored (network loss, 5xx): a retry reuses its key.
  const [unknownOutcome, setUnknownOutcome] = useState(false);
  // One key per exact body until the server answers it, so a retry after a lost response
  // returns the same schedule instead of creating a second one.
  const key = useRef<{ body: string; key: string } | null>(null);
  const s = t.schedules;

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (pending) return;
    const body: CreateScheduleBody = { cron: cron.trim(), timezone: timezone.trim(), overlap, misfire, ...(skipChoice === '' ? {} : { skip_unchanged: skipChoice === 'true' }), run: profile === STAGED_RUN_BODY.profile ? STAGED_RUN_BODY : RUN_BODY };
    const text = JSON.stringify(body);
    if (key.current?.body !== text) key.current = { body: text, key: newKey() };
    setPending(true);
    setError(null);
    setDone(false);
    try {
      await api.createSchedule(projectId, body, key.current.key);
      key.current = null;
      setCron('');
      setDone(true);
      onCreated();
    } catch (err) {
      setError(describeError(err));
      setUnknownOutcome(retryable(err));
    } finally {
      setPending(false);
    }
  }

  return <form className="form-grid" onSubmit={submit} aria-label={s.create}>
    <div className="field schedule-profile">
      <label>{k.label}<select value={profile} onChange={e => setProfile(e.target.value as typeof profile)} aria-describedby={`${projectId}-profile-note`}>
        {[RUN_BODY.profile, STAGED_RUN_BODY.profile].map(v => <option key={v} value={v}>{k.names[v]}</option>)}
      </select></label>
      {profile === STAGED_RUN_BODY.profile
        ? <StagedNote id={`${projectId}-profile-note`} analysis={project?.analysis ?? null} setup={setup} projectId={projectId} canManage isAdmin={isAdmin} />
        : <p id={`${projectId}-profile-note`} className="small">{k.staged}: {k.line}</p>}
    </div>
    <div className="field">
      <label>{s.cron}<input value={cron} onChange={e => setCron(e.target.value)} required maxLength={200} spellCheck={false} /></label>
      <p className="small">{s.cronHint}</p>
    </div>
    <div className="field">
      <label>{s.timezone}<input value={timezone} onChange={e => setTimezone(e.target.value)} required maxLength={64} spellCheck={false} /></label>
      <p className="small">{s.timezoneHint}</p>
    </div>
    <div className="field">
      <label>{s.overlap}<select value={overlap} onChange={e => setOverlap(e.target.value)}>
        {Object.entries(s.overlapLabels).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select></label>
    </div>
    <div className="field">
      <label>{s.misfire}<select value={misfire} onChange={e => setMisfire(e.target.value)}>
        {Object.entries(s.misfireLabels).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select></label>
    </div>
    <div className="field">
      <label>{s.skipChoice}<select value={skipChoice} onChange={e => setSkipChoice(e.target.value)} aria-describedby={`${projectId}-skip-hint`}>
        {Object.entries(s.skipChoiceLabels).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select></label>
      <p id={`${projectId}-skip-hint`} className="small">{s.skipChoiceHint}</p>
    </div>
    <button type="submit" className="primary" disabled={pending} aria-busy={pending}>{pending ? s.creating : s.create}</button>
    {error && <><ErrorNote error={error} />{unknownOutcome && <p className="small">{s.retryNote}</p>}</>}
    {done && <p role="status">{s.created}</p>}
  </form>;
}
