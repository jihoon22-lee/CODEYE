import { Suspense, useEffect, useState } from 'react';
import { LoadError, Skeleton } from './LoadState';
import type { Api, Setup, SetupTool } from './api';
import { DoctorView } from './LazyDoctor';
import { describeError, formatInstant, type ErrorText } from './format';
import { CopyText } from './CopyText';
import { HelpLink } from './HelpLink';
import { ko } from './locales/ko';
import { TOOL_GROUPS, groupOfEcosystem, toolGroupNames, toolTexts, type ToolGroup } from './locales/tools-ko';

const t = ko.tools;

// The tools panel: the tools `codeye up` found (<state>/tools.json) grouped by language, the
// groups of the languages in the user's projects first and open, what a missing tool costs, the
// model and platform source access. A controller that recorded no setup (started
// on its own) does not know its nodes' tools; there the doctor file view stays. Tool paths and
// hints reach administrators only.
export function ToolsView({ api, onOpenCode, onRuntimePaths }: { api: Api; onOpenCode?: () => void; onRuntimePaths?: () => void }) {
  const [setup, setSetup] = useState<Setup | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [loads, setLoads] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setError(null);
    api.getSetup(controller.signal, { languages: true }).then(setSetup, e => { if (!controller.signal.aborted) setError(describeError(e)); });
    return () => controller.abort();
  }, [api, loads]);
  // What the screen is, that CODEYE installs nothing and how a platform token is set are in the guide.
  const head = <section className="page-head" aria-labelledby="tools-title"><h1 id="tools-title">{t.title}</h1><HelpLink href={ko.help.tools} /></section>;
  if (error) return <>{head}<section className="section"><LoadError error={error} prefix={t.failed} onRetry={() => setLoads(n => n + 1)} retryLabel={t.reload} /></section></>;
  if (!setup) return <>{head}<section className="section"><Skeleton label={t.loading} shape="table" count={6} /></section></>;
  const openCode = setup.is_admin && onOpenCode && <button type="button" onClick={onOpenCode}>{ko.accounts.admin.tabs.opencode}</button>;
  const runtimePaths = setup.is_admin && onRuntimePaths && <button type="button" onClick={onRuntimePaths}>{ko.accounts.admin.tabs.runtimes}</button>;
  if (setup.tools === null && setup.model === null) return <>{runtimePaths}{openCode}<Suspense fallback={<Skeleton label={t.loading} shape="block" />}><DoctorView /></Suspense></>;
  const tools = setup.tools?.tools ?? [];
  const status = (s: string) => (Object.hasOwn(t.statuses, s) ? t.statuses[s] : t.statusUnknown(s));
  const model = setup.model;
  const probe = model?.probe && Object.hasOwn(t.probes, model.probe) ? t.probes[model.probe] : t.probes.not_probed;
  const modelStatus = setup.is_admin && model?.configured && model.id
    ? t.modelSet(model.id, probe)
    : setup.available.model_review?.available === true || (setup.available.model_review === undefined && model?.configured)
      ? t.modelAvailable
      : model?.configured ? t.modelUnavailable : t.modelNone;
  return <>
    {head}
    <section className="section" aria-labelledby="tools-table">
      <h2 id="tools-table" className="visually-hidden">{t.table}</h2>
      {runtimePaths}
      {setup.tools?.detected_at && <p className="small">{t.detectedAt(formatInstant(setup.tools.detected_at))}</p>}
      {tools.length === 0 ? <p>{t.none}</p> : <ToolGroups tools={tools} languages={setup.project_languages} admin={setup.is_admin} status={status} />}
      {!setup.is_admin && <p className="small">{t.pathsAdminOnly}</p>}
      {/* How to pick up an installed tool: folded under the command, which an administrator copies. */}
      {setup.is_admin && tools.some(x => x.status !== 'found') && <details className="disclosure" data-add-after>
        <summary>{t.addAfterTitle}</summary>
        <p className="small">{t.addAfter}</p><CopyText text="codeye up" label={t.command} />
      </details>}
    </section>
    <section className="section" aria-labelledby="tools-setup">
      <h2 id="tools-setup" className="visually-hidden">{t.model}</h2>
      <dl>
        <dt>{t.model}</dt>
        <dd>{modelStatus}{openCode && <div className="actions">{openCode}</div>}</dd>
        <dt>{t.git}</dt>
        <dd>{setup.git?.available ? t.gitOn(setup.git.hosts.join(', ')) : t.gitOff}</dd>
        <dt>{t.folders}</dt>
        <dd>{t.foldersNote}</dd>
        {(setup.github_connections?.length ?? 0) > 0 && <>
          <dt>{t.githubConnections}</dt>
          <dd><ul className="plain">{setup.github_connections?.map(g => <li key={g.host}><code>{g.host}</code> {g.account ? t.githubAccount(g.account) : g.token ? t.githubConfigured : t.githubPublic}</li>)}</ul></dd>
        </>}
      </dl>
    </section>
  </>;
}

// The groups in screen order: with the languages of the user's projects, those groups first (and
// open), then the common tools, then the rest folded; without them (an older server, no report
// yet) the fixed language order, all open. A tool without Korean texts goes to the common group.
function ToolGroups({ tools, languages, admin, status }: { tools: SetupTool[]; languages: string[] | undefined; admin: boolean; status: (s: string) => string }) {
  const groupOf = (name: string): ToolGroup => (Object.hasOwn(toolTexts, name) ? toolTexts[name]!.group : 'common');
  const yours = new Set((languages ?? []).map(groupOfEcosystem).filter((g): g is ToolGroup => g !== null));
  const order = yours.size === 0 ? TOOL_GROUPS : [...TOOL_GROUPS.filter(g => yours.has(g)), 'common' as const, ...TOOL_GROUPS.filter(g => g !== 'common' && !yours.has(g))];
  return <>{order.map(group => {
    const members = tools.filter(x => groupOf(x.name) === group);
    if (members.length === 0) return null;
    const name = toolGroupNames[group];
    const found = members.filter(x => x.status === 'found').length;
    return <details key={group} className="tool-group" data-group={group} open={yours.size === 0 || group === 'common' || yours.has(group)}>
      <summary>
        <h3>{name}</h3>
        <span className="small">{t.groupCount(found, members.length)}</span>
        {yours.has(group) && <span className="pill tone-plain">{t.groupYours}</span>}
      </summary>
      <div className="table stack"><table role="table">
        <caption className="visually-hidden">{t.groupCaption(name)}</caption>
        <thead role="rowgroup"><tr role="row">{t.columns.map(c => <th key={c} scope="col" role="columnheader">{c}</th>)}</tr></thead>
        <tbody role="rowgroup">{members.map(x => <ToolRow key={x.name} tool={x} admin={admin} status={status} />)}</tbody>
      </table></div>
    </details>;
  })}</>;
}

// The command to copy: the first `quoted` part of the service's hint, else the hint itself.
function installCommand(hint: string): string {
  return /`([^`]+)`/.exec(hint)?.[1] ?? hint;
}

function ToolRow({ tool, admin, status }: { tool: SetupTool; admin: boolean; status: (s: string) => string }) {
  const text = Object.hasOwn(toolTexts, tool.name) ? toolTexts[tool.name]! : null;
  const found = tool.status === 'found';
  const [c0, c1, c2, c3] = t.columns;
  return <tr data-tool={tool.name} className={found ? undefined : 'missing'} role="row">
    <th scope="row" role="rowheader" data-label={c0}>{tool.name}</th>
    <td role="cell" data-label={c1}>{text?.purpose ?? t.unknownPurpose}</td>
    <td role="cell" data-label={c2}>{status(tool.status)}</td>
    <td role="cell" data-label={c3}>{found
      ? <>{tool.version ?? '—'}{admin && tool.path && <><br /><code>{tool.path}</code></>}</>
      : <>
        <span>{text?.loses ?? t.unknownLoses}</span>
        {admin && tool.hint && <details className="disclosure install">
          <summary>{t.installCommand}</summary>
          <CopyText text={installCommand(tool.hint)} />
          {installCommand(tool.hint) !== tool.hint && <p className="small">{tool.hint}</p>}
        </details>}
      </>}</td>
  </tr>;
}
