import { useState, type FormEvent } from 'react';
import type { AgentLimits, AgentQueue } from './api';
import { agentsKo as k } from './locales/agents-ko';
import { activityLabels } from './AgentActivity';

export function AgentQueuePanel({ queue, busy, refresh, save }: {
  queue: AgentQueue; busy: boolean; refresh: () => void; save: (changes: Partial<AgentLimits>) => Promise<boolean>;
}) {
  const [active, setActive] = useState<string>(), [requests, setRequests] = useState<string>();
  const [enabled, setEnabled] = useState<boolean>();
  const max = queue.max_active_agents;
  const activeText = active ?? String(max), requestText = requests ?? String(queue.max_model_requests);
  const on = enabled ?? queue.review_workflow;
  const valid = (x: string) => /^\d+$/.test(x) && Number(x) <= 10000;
  const changed = Number(activeText) !== max || Number(requestText) !== queue.max_model_requests || on !== queue.review_workflow;
  const canSave = !busy && valid(activeText) && valid(requestText) && changed;
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!canSave) return;
    const ok = await save({
      ...(Number(activeText) !== max && { max_active_agents: Number(activeText) }),
      ...(Number(requestText) !== queue.max_model_requests && { max_model_requests: Number(requestText) }),
      ...(on !== queue.review_workflow && { review_workflow: on }),
    });
    if (ok) { setActive(undefined); setRequests(undefined); setEnabled(undefined); }
  }
  return <section className="agent-queue" aria-labelledby="agent-queue-title">
    <div className="agent-heading"><h3 id="agent-queue-title">{k.queue}</h3>
      <button type="button" className="secondary" disabled={busy} onClick={refresh}>{k.refresh}</button></div>
    <div className="agent-activity">
      <strong>{k.seats(max, queue.active)} · {k.pending(queue.queued)}</strong>
      {max > 0 && <meter aria-label={k.limit} min={0} max={max} value={Math.min(max, queue.active)} />}
      {max === 0 && <p>{k.stopped}</p>}
      {queue.active > max && <p>{k.draining}</p>}
      {queue.recovery_required > 0 && <p>{k.recovering(queue.recovery_required)}</p>}
      {queue.queued > 0 && <p>{activityLabels(queue.waiting, k.waits)}</p>}
    </div>
    {queue.nodes.length > 0 && <div className="agent-nodes"><h4>{k.byNode}</h4>
      <ul className="plain">{queue.nodes.map(n => <li key={n.id}>
        <strong>{n.name}</strong> <span>{k.seatsInUse(n.active)} · {k.pending(n.queued)}</span>
        <small>{[activityLabels(n.active_roles, k.roles), activityLabels(n.waiting, k.waits)].filter(Boolean).join(' · ')}</small>
      </li>)}</ul>
    </div>}
    <form onSubmit={submit} aria-label={k.limits}>
      <div className="agent-limits">
        <label>{k.limit}<input type="number" min="0" max="10000" required disabled={busy} value={activeText} onChange={e => setActive(e.target.value)} /></label>
        <label>{k.model}<input type="number" min="0" max="10000" required disabled={busy} value={requestText} onChange={e => setRequests(e.target.value)} /></label>
      </div>
      <small className="small">{k.help}</small>
      <div className="field"><label className="inline">
        <input type="checkbox" checked={on} disabled={busy} onChange={e => setEnabled(e.target.checked)} />{k.control}
      </label><small className="small">{k.effect}</small></div>
      <button type="submit" disabled={!canSave}>{k.save}</button>
    </form>
  </section>;
}
