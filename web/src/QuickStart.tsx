import { useId, useState, type FormEvent } from 'react';
import { RUN_BODY, SETUP_AVAILABLE_KEYS, STAGED_RUN_BODY, TEST_RUN_BODY, type AnalysisChoices, type Api, type Project, type Provider, type Setup } from './api';
import { describeError, isTerminalRun, type ErrorText } from './format';
import type { Idempotency } from './idempotency';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';
import { CHOICE_AVAILABILITY, choiceLocked, choicesFor, parseTarget, quickBody, unavailableReason } from './quickStart';
import { ErrorNote } from './RunPanel';
import { INLINE_DEFAULT_LIMIT, pullRequestRunBody } from './pullRequest';
import { StagedNote } from './StagedChoice';

// projectHref: the address of a project screen (its management tab with manage), for the links
// to an archived project the input matched.
type Props = { api: Api; userId: string; idempotency: Idempotency; setup: Setup | null; providers: Provider[]; isAdmin?: boolean; onStarted: (project: Project, runId: string) => void;
  projectHref?: (projectId: string, manage?: boolean) => string };

// The first screen for every user: one field (a Git address, or a folder on the server the user
// may read) and the analyze button. The project is registered (or the user's existing one of the
// same folder or repository opened), a run is requested unless one is still going, and the
// caller opens that run.
export function QuickStart({ api, userId, idempotency, setup, providers, isAdmin = false, onStarted, projectHref }: Props) {
  const [input, setInput] = useState('');
  const [name, setName] = useState('');
  const [branch, setBranch] = useState<string | null>(null); // null: follow the address
  const [touched, setTouched] = useState<Partial<AnalysisChoices>>({});
  const [linkChoice, setLinkChoice] = useState<'project' | 'include' | 'omit'>('project');
  // The line comments of the result comment: the project's choice, on (the default limit) or off.
  const [inlineChoice, setInlineChoice] = useState<'project' | 'on' | 'off'>('project');
  const [comment, setComment] = useState<boolean | null>(null); // null: the project's remembered choice
  const [withTests, setWithTests] = useState(false);
  const [staged, setStaged] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [serverError, setServerError] = useState<ErrorText | null>(null);
  const [submitting, setSubmitting] = useState(false);
  // The input matched a project that is archived: it takes no run, so say so and link to it.
  const [archived, setArchived] = useState<Project | null>(null);
  const uid = useId();
  const q = t.quick;
  const k = analysisStagesKo.choice;
  const parsed = parseTarget(input).target;
  const kind = parsed?.kind ?? 'local';
  const choices = choicesFor(kind, setup, touched);
  const canTest = choices.run_build_scripts && !choiceLocked(setup, 'run_build_scripts');
  const shownBranch = branch ?? (parsed?.kind === 'git' ? parsed.branch ?? '' : '');
  const pullRequest = parsed?.kind === 'git' ? parsed.pullRequest ?? null : null;
  // A pull request is analysed the standard way only.
  const stagedOn = staged && pullRequest === null;
  // What this service does not offer the user, said plainly under the field.
  const limits = SETUP_AVAILABLE_KEYS.flatMap(key => { const r = unavailableReason(setup, key); return r ? [[key, r] as const] : []; });

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (submitting) return;
    setServerError(null);
    setArchived(null);
    const { target, error: invalid } = parseTarget(input);
    if (!target) { setError(invalid); return; }
    const { body, error: refused } = quickBody(target, name, shownBranch, choices, providers, setup);
    if (!body) { setError(refused); return; }
    setError(null);
    setSubmitting(true);
    const reviewBody = withTests && canTest ? TEST_RUN_BODY : RUN_BODY;
    const runBody = stagedOn ? STAGED_RUN_BODY : reviewBody;
    try {
      const project = await api.createProject(body);
      if (project.archived_at) {
        setArchived(project);
        return;
      }
      const active = project.activity?.run;
      let runId: string;
      if (target.kind === 'git' && target.pullRequest) {
        // A pull request always gets a new run on its current head; an explicit comment
        // choice is remembered for the project.
        const saved = project.analysis;
        const omitLink = linkChoice === 'omit';
        const changeLink = linkChoice !== 'project' && (!saved || (saved.omit_comment_report_link ?? false) !== omitLink);
        if (changeLink && (!project.can_manage || !saved)) {
          setError(t.pullRequest.linkPermission);
          return;
        }
        const inlineLimit = inlineChoice === 'off' ? 0 : INLINE_DEFAULT_LIMIT;
        const changeInline = inlineChoice !== 'project' && (!saved || (saved.inline_comment_limit ?? INLINE_DEFAULT_LIMIT) !== inlineLimit);
        if (changeInline && (!project.can_manage || !saved)) {
          setError(t.pullRequest.inlinePermission);
          return;
        }
        const changeComment = comment !== null && (saved?.comment_on_pull_request ?? false) !== comment;
        if (project.can_manage && saved && (changeLink || changeComment || changeInline)) {
          await api.setProjectAnalysis(project.id, { ...saved,
            ...(comment !== null ? { comment_on_pull_request: comment } : {}),
            ...(changeLink ? { omit_comment_report_link: omitLink } : {}),
            ...(changeInline ? { inline_comment_limit: inlineLimit } : {}),
          });
        }
        const body = pullRequestRunBody(target.pullRequest, comment, reviewBody.profile);
        const key = idempotency.keyFor(userId, project.id, body);
        const ack = await api.createPullRequestRun(project.id, key, target.pullRequest, comment, reviewBody.profile);
        idempotency.complete(userId, project.id, body);
        runId = ack.id;
      } else if (runBody === RUN_BODY && active && !isTerminalRun(active.status)) {
        runId = active.id;
      } else {
        const key = idempotency.keyFor(userId, project.id, runBody);
        const ack = await api.createRun(project.id, key, runBody);
        idempotency.complete(userId, project.id, runBody);
        runId = ack.id;
      }
      setInput('');
      setName('');
      setBranch(null);
      setTouched({});
      setComment(null);
      setLinkChoice('project');
      setInlineChoice('project');
      setWithTests(false);
      setStaged(false);
      onStarted(project, runId);
    } catch (e) {
      setServerError(describeError(e));
    } finally {
      setSubmitting(false);
    }
  }

  const box = (key: keyof AnalysisChoices, label: string, help: string) => {
    const locked = choiceLocked(setup, key);
    const reason = unavailableReason(setup, CHOICE_AVAILABILITY[key]);
    return <div className="field">
      <label className="inline"><input type="checkbox" name={key} checked={choices[key]} disabled={locked} aria-describedby={`${uid}-${key}-help${reason ? ` ${uid}-${key}-reason` : ''}`}
        onChange={e => { const checked = e.target.checked; setTouched(x => ({ ...x, [key]: checked })); }} /> {label}</label>
      <small id={`${uid}-${key}-help`} className="small">{help}</small>
      {reason && <small id={`${uid}-${key}-reason`} className="small unavailable" data-unavailable={key}>{q.unavailable(reason)}</small>}
    </div>;
  };

  return <form className="quick-form" onSubmit={submit} noValidate aria-labelledby={`${uid}-title`}>
    <h3 id={`${uid}-title`}>{q.title}</h3>
    <div className="field">
      <label htmlFor="start-target">{q.field}</label>
      <input id="start-target" type="text" autoComplete="off" spellCheck={false} placeholder={q.placeholder} value={input}
        aria-invalid={error !== null} aria-describedby={`${uid}-help${error ? ` ${uid}-error` : ''}`}
        onChange={e => { setInput(e.target.value); setError(null); }} />
      <small id={`${uid}-help`} className="small">{q.help}</small>
      {error && <small id={`${uid}-error`} role="alert" className="error">{error}</small>}
      {archived && <div role="alert" className="notice">
        <p>{q.archivedMatch(archived.name)}</p>
        <p>
          {projectHref && <a href={projectHref(archived.id)}>{q.openArchived}</a>}
          {archived.can_manage ? projectHref && <> · <a href={projectHref(archived.id, true)}>{q.unarchiveLink}</a></>
            : <> {t.projectManage.archivedAskManager}</>}
        </p>
      </div>}

    </div>
    <fieldset className="analysis-choice">
      <legend>{k.label}</legend>
      <label className="inline"><input type="radio" name={`${uid}-profile`} checked={!stagedOn} onChange={() => setStaged(false)} /> {k.standard}</label>
      <label className="inline"><input type="radio" name={`${uid}-profile`} checked={stagedOn} disabled={pullRequest !== null} aria-describedby={`${uid}-staged-note`} onChange={() => setStaged(true)} /> {k.staged}</label>
      {pullRequest !== null ? <p id={`${uid}-staged-note`} className="small">{k.pullRequest}</p>
        : stagedOn ? <StagedNote id={`${uid}-staged-note`} analysis={choices} setup={setup} isAdmin={isAdmin} turnOn={key => setTouched(x => ({ ...x, [key]: true }))} />
        : <p id={`${uid}-staged-note`} className="small">{k.staged}: {k.line}</p>}
    </fieldset>
    {limits.length > 0 && <details id="start-unavailable" className="limits-note small">
      <summary>{q.limitsTitle} · {q.limitsCount(limits.length)}</summary>
      <ul className="plain">{limits.map(([key, reason]) => <li key={key} data-unavailable={key}>{q.limitLabels[key] ?? key}: {reason}</li>)}</ul>
    </details>}
    <details>
      <summary>{q.advanced}</summary>
      <div className="form-grid">
      <div className="field">
        <label htmlFor={`${uid}-name`}>{q.name}</label>
        <input id={`${uid}-name`} type="text" maxLength={200} autoComplete="off" value={name} onChange={e => setName(e.target.value)} />
      </div>
      {kind === 'git' && <div className="field">
        <label htmlFor={`${uid}-branch`}>{q.branch}</label>
        <input id={`${uid}-branch`} type="text" autoComplete="off" spellCheck={false} value={shownBranch} onChange={e => setBranch(e.target.value)} />
      </div>}
      {box('send_source_to_model', q.sendSource, q.sendSourceHelp)}
      {box('run_build_scripts', q.runBuildScripts, q.runBuildScriptsHelp)}
      <div className="field">
        <label className="inline"><input type="checkbox" checked={stagedOn || (withTests && canTest)} disabled={!canTest || stagedOn} aria-describedby={`${uid}-tests-help`}
          onChange={e => setWithTests(e.target.checked)} /> {q.withTests}</label>
        <small id={`${uid}-tests-help`} className="small">{q.withTestsHelp}</small>
      </div>
      {box('fetch_dependencies', q.fetchDependencies, q.fetchDependenciesHelp)}
      {pullRequest !== null && <div className="field">
        <label className="inline"><input type="checkbox" checked={comment ?? false} aria-describedby={`${uid}-comment-help`} onChange={e => setComment(e.target.checked)} /> {t.pullRequest.commentBox}</label>
        <label htmlFor={`${uid}-report-link`}>{t.pullRequest.linkLabel}</label>
        <select id={`${uid}-report-link`} value={linkChoice} onChange={e => setLinkChoice(e.target.value as typeof linkChoice)}>
          <option value="project">{t.pullRequest.linkProject}</option>
          <option value="include">{t.pullRequest.linkInclude}</option>
          <option value="omit">{t.pullRequest.linkOmit}</option>
        </select>
        <small className="small">{t.pullRequest.linkHelp}</small>
        <label htmlFor={`${uid}-inline`}>{t.pullRequest.inlineLabel}</label>
        <select id={`${uid}-inline`} value={inlineChoice} aria-describedby={`${uid}-inline-help`} onChange={e => setInlineChoice(e.target.value as typeof inlineChoice)}>
          <option value="project">{t.pullRequest.inlineProject}</option>
          <option value="on">{t.pullRequest.inlineOn}</option>
          <option value="off">{t.pullRequest.inlineOff}</option>
        </select>
        <small id={`${uid}-inline-help`} className="small">{t.pullRequest.inlineHelp}</small>
        <small id={`${uid}-comment-help`} className="small">{t.pullRequest.commentHelp}</small>
      </div>}
      </div>
    </details>
    <button id="start-submit" type="submit" className="primary" disabled={submitting} aria-busy={submitting}>{submitting ? q.submitting : q.submit}</button>
    {serverError && <ErrorNote error={serverError} />}
  </form>;
}
