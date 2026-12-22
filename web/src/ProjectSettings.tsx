import { useId, useState, type FormEvent } from 'react';
import { ApiError, type AnalysisChoices, type Api, type Project, type ProjectDeletion, type Setup } from './api';
import { describeError, type ErrorText } from './format';
import type { ProjectGitHubPermissions } from './githubCredentials';
import { ProjectCapabilities } from './GitHubPermissions';
import { githubPermissionsKo, projectGitHubPermissionsKo } from './locales/github-credentials-ko';
import { ko } from './locales/ko';
import { ErrorNote } from './RunPanel';
import { HelpLink } from './HelpLink';
import { CHOICE_AVAILABILITY, choiceLocked, unavailableReason } from './quickStart';

const t = ko.projectManage;

// The analysis choices, rename, archive and delete (docs/GUIDE.md). The server decides every
// permission; the controls follow can_manage (owner, manager) and can_delete (owner). setup says
// which choices the service refuses this user (null: none known).
export function ProjectSettings({ api, project, setup = null, onChanged, onDeleted, onForbidden }: {
  api: Api; project: Project; setup?: Setup | null; onChanged: (project: Project) => void; onDeleted: (d: ProjectDeletion) => void; onForbidden: () => void;
}) {
  return <section className="panel project-settings form-grid" aria-labelledby="manage-title">
    {/* What renaming and archiving do is in the guide; what deleting removes stays on the screen. */}
    <div className="page-head"><h2 id="manage-title">{t.title}</h2><HelpLink href={ko.help.manage} /></div>
    <AnalysisChoicesControl api={api} project={project} setup={setup} onChanged={onChanged} onForbidden={onForbidden} />
    {project.can_manage ? <>
      <RenameForm api={api} project={project} onChanged={onChanged} onForbidden={onForbidden} />
      <ArchiveControl api={api} project={project} onChanged={onChanged} onForbidden={onForbidden} />
      <RepositorySettingsControl api={api} project={project} onChanged={onChanged} onForbidden={onForbidden} />
      {project.source.kind === 'git' && <GitHubPermissionsControl api={api} project={project} setup={setup} onForbidden={onForbidden} />}
    </> : <p className="small">{t.managerOnly}</p>}
    {project.can_delete ? <DeleteControl api={api} project={project} onDeleted={onDeleted} onForbidden={onForbidden} />
      : <section aria-labelledby="delete-title"><h3 id="delete-title">{t.deleteTitle}</h3><p className="small">{t.ownerOnly}</p></section>}
  </section>;
}

type Common = { api: Api; project: Project; onForbidden: () => void };

function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorText | null>(null);
  async function run<T>(action: () => Promise<T>, onForbidden: () => void): Promise<T | null> {
    setBusy(true);
    setError(null);
    try {
      return await action();
    } catch (e) {
      setError(describeError(e));
      // A 403 means the role changed: re-read the project so the controls follow it.
      if (e instanceof ApiError && e.status === 403) onForbidden();
      return null;
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, setError, run };
}

function RenameForm({ api, project, onChanged, onForbidden }: Common & { onChanged: (project: Project) => void }) {
  const [name, setName] = useState(project.name);
  const [done, setDone] = useState(false);
  const { busy, error, setError, run } = useAction();
  const trimmed = name.trim();
  // As at registration: up to 200 characters (code points), however many bytes they take.
  const tooLong = [...trimmed].length > 200;
  async function submit(e: FormEvent) {
    e.preventDefault();
    setDone(false);
    if (trimmed === '' || tooLong) {
      setError({ message: t.renameInvalid, detail: null, requestId: null });
      return;
    }
    const next = await run(() => api.renameProject(project.id, trimmed), onForbidden);
    if (next) {
      setName(next.name);
      setDone(true);
      onChanged(next);
    }
  }
  return <form className="form-cell" onSubmit={submit} aria-labelledby="rename-title" noValidate>
    <h3 id="rename-title">{t.renameTitle}</h3>
    <label className="field">{t.renameLabel}
      <input value={name} onChange={e => { setName(e.target.value); setDone(false); }} required aria-invalid={trimmed === '' || tooLong ? true : undefined} />
    </label>
    <div className="actions">
      <button type="submit" disabled={busy || trimmed === project.name} aria-busy={busy}>{busy ? t.renameSaving : t.renameSave}</button>
    </div>
    {done && <p role="status">{t.renamed}</p>}
    {error && <ErrorNote error={error} />}
  </form>;
}

function ArchiveControl({ api, project, onChanged, onForbidden }: Common & { onChanged: (project: Project) => void }) {
  const { busy, error, run } = useAction();
  const archived = project.archived_at != null;
  async function toggle() {
    const next = await run(() => api.setProjectArchived(project.id, !archived), onForbidden);
    if (next) onChanged(next);
  }
  return <section className="form-cell" aria-labelledby="archive-title">
    <h3 id="archive-title">{t.archiveTitle}</h3>
    <div className="actions">
      <button type="button" onClick={() => void toggle()} disabled={busy} aria-busy={busy}>
        {archived ? (busy ? t.unarchiving : t.unarchive) : (busy ? t.archiving : t.archive)}
      </button>
    </div>
    {error && <ErrorNote error={error} />}
  </section>;
}

const CHOICES: { key: keyof AnalysisChoices; label: string; help: string }[] = [
  { key: 'send_source_to_model', label: ko.quick.sendSource, help: ko.quick.sendSourceHelp },
  { key: 'run_build_scripts', label: ko.quick.runBuildScripts, help: ko.quick.runBuildScriptsHelp },
  { key: 'fetch_dependencies', label: ko.quick.fetchDependencies, help: ko.quick.fetchDependenciesHelp },
];

// The three choices of registration, turned on and off for the project's next runs. The box shows
// the stored choice; one the service refuses this user is disabled with the reason, as at
// registration, and keeps its stored value when another box is saved. The choices are sent whole,
// as the server stores them, and one save at a time so none is sent from a stale set. A member
// who may not manage sees the boxes disabled.
function AnalysisChoicesControl({ api, project, setup, onChanged, onForbidden }: Common & { setup: Setup | null; onChanged: (project: Project) => void }) {
  const { busy, error, run } = useAction();
  const [saving, setSaving] = useState<keyof AnalysisChoices | null>(null);
  const uid = useId();
  const choices = project.analysis;
  if (!choices) return null;
  const manage = project.can_manage;
  async function change(key: keyof AnalysisChoices, value: boolean) {
    if (!choices || !manage || choiceLocked(setup, key)) return;
    setSaving(key);
    const next = await run(() => api.setProjectAnalysis(project.id, { ...choices, [key]: value }), onForbidden);
    setSaving(null);
    if (next) onChanged(next);
  }
  return <section className="form-cell" aria-labelledby={`${uid}-title`} data-analysis-choices>
    <h3 id={`${uid}-title`}>{t.analysisTitle}</h3>
    {CHOICES.map(({ key, label, help }) => {
      const locked = choiceLocked(setup, key);
      const reason = unavailableReason(setup, CHOICE_AVAILABILITY[key]);
      return <div className="field" key={key}>
        <label className="inline"><input type="checkbox" name={key} checked={choices[key]} disabled={!manage || locked || busy} aria-busy={saving === key}
          aria-describedby={`${uid}-${key}-help${reason ? ` ${uid}-${key}-reason` : ''}`}
          onChange={e => void change(key, e.target.checked)} /> {label}{saving === key ? ` ${t.analysisSaving}` : ''}</label>
        <small id={`${uid}-${key}-help`} className="small">{help}</small>
        {reason && <small id={`${uid}-${key}-reason`} className="small unavailable" data-unavailable={key}>{ko.quick.unavailable(reason)}</small>}
      </div>;
    })}
    <p className="small">{manage ? t.analysisNext : ko.improve.needsManager}</p>
    {error && <ErrorNote error={error} />}
  </section>;
}

// The repository's .codeye.yml is applied unless the project ignores it (docs/GUIDE.md). The file
// can only narrow its own analysis; the switch turns it off for this project's runs. The choices
// are sent whole, as the server stores them.
function RepositorySettingsControl({ api, project, onChanged, onForbidden }: Common & { onChanged: (project: Project) => void }) {
  const { busy, error, run } = useAction();
  const choices = project.analysis;
  if (!choices) return null;
  const ignored = choices.ignore_repository_settings === true;
  async function toggle() {
    if (!choices) return;
    const next = await run(() => api.setProjectAnalysis(project.id, { ...choices, ignore_repository_settings: !ignored }), onForbidden);
    if (next) onChanged(next);
  }
  return <section className="form-cell" aria-labelledby="repository-settings-title">
    <h3 id="repository-settings-title">{t.repositorySettingsTitle}</h3>
    <p role="status">{ignored ? t.repositorySettingsIgnored : t.repositorySettingsApplied}</p>
    {/* What the file may change: a side explanation, folded under one line. */}
    <details className="disclosure" data-repository-settings-explain><summary>{t.repositorySettingsWhat}</summary><p className="small">{t.repositorySettingsExplain}</p></details>
    <div className="actions">
      <button type="button" onClick={() => void toggle()} disabled={busy} aria-busy={busy}>
        {busy ? t.repositorySettingsSaving : ignored ? t.repositorySettingsApply : t.repositorySettingsIgnore}
      </button>
    </div>
    {error && <ErrorNote error={error} />}
  </section>;
}

// Whether the project's own credentials may do its GitHub work on its repository. GitHub is asked
// only when the button is pressed, and the answer holds nothing back.
function GitHubPermissionsControl({ api, project, setup, onForbidden }: Common & { setup: Setup | null }) {
  const { busy, error, run } = useAction();
  const [result, setResult] = useState<ProjectGitHubPermissions | null>(null);
  async function check() {
    setResult(await run(() => api.checkProjectGitHubPermissions(project.id), onForbidden));
  }
  return <section aria-labelledby="github-permissions-title" data-github-permissions>
    <h3 id="github-permissions-title">{projectGitHubPermissionsKo.title}</h3>
    <p className="small">{projectGitHubPermissionsKo.explain}</p>
    <div className="actions">
      <button type="button" onClick={() => void check()} disabled={busy} aria-busy={busy}>{busy ? githubPermissionsKo.checking : githubPermissionsKo.submit}</button>
    </div>
    {error && <ErrorNote error={{ ...error, message: `${githubPermissionsKo.failed} ${error.message}` }} />}
    {result && <ProjectCapabilities result={result} account={setup?.github_connections?.find(g => g.host === result.host)?.account ?? null} />}
  </section>;
}

// Deletion asks for the project's name, typed exactly, after saying what goes.
function DeleteControl({ api, project, onDeleted, onForbidden }: Common & { onDeleted: (d: ProjectDeletion) => void }) {
  const [typed, setTyped] = useState('');
  const { busy, error, run } = useAction();
  const matches = typed === project.name && project.name !== '';
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!matches) return;
    const d = await run(() => api.deleteProject(project.id), onForbidden);
    if (d) onDeleted(d);
  }
  return <form onSubmit={submit} aria-labelledby="delete-title" className="danger-zone">
    <h3 id="delete-title">{t.deleteTitle}</h3>
    <p>{t.deleteExplain}</p>
    <ul>{t.deleteItems.map(item => <li key={item}>{item}</li>)}</ul>
    <p className="small">{t.deleteKept}</p>
    <p className="small">{t.deleteActive}</p>
    <p className="small">{t.deleteBackground}</p>
    <label className="field">{t.deleteConfirmLabel(project.name)}
      <input value={typed} onChange={e => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
    </label>
    <div className="actions">
      <button type="submit" className="danger" disabled={!matches || busy} aria-busy={busy}>{busy ? t.deleting : t.delete}</button>
    </div>
    {error && <ErrorNote error={error} />}
  </form>;
}
