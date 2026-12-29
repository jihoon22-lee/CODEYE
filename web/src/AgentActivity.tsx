import type { AgentCounts } from './api';
import { agentsKo as k } from './locales/agents-ko';

export function activityLabels(counts: Record<string, number>, names: Record<string, string>): string {
  return Object.entries(counts).filter(([, n]) => n > 0)
    .map(([key, n]) => k.item(Object.hasOwn(names, key) ? names[key]! : k.unknown, n)).join(' · ');
}

export function AgentActivity({ work }: { work: AgentCounts }) {
  const active = activityLabels(work.active_roles, k.roles), waiting = activityLabels(work.waiting, k.waits);
  return <div className="agent-activity">
    <strong>{k.atWork(work.active, work.queued, work.finished)}</strong>
    {active && <p>{active}</p>}
    {waiting && <p>{waiting}</p>}
    {work.failed > 0 && <p>{k.failure(work.failed)}</p>}
    {work.recovery_required > 0 && <p className="notice-line">{k.recovering(work.recovery_required)}</p>}
  </div>;
}
