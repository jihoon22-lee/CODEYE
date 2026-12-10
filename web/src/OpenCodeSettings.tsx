import { Fragment, useEffect, useId, useState, type FormEvent } from 'react';
import { LoadError, Skeleton } from './LoadState';
import { ApiError, type Api, type OpenCodeLogin, type OpenCodeDetection, type OpenCodeSettingsInput, type OpenCodeSettings as Settings } from './api';
import { describeError, type ErrorText } from './format';
import { ko } from './locales/ko';
import { ErrorNote } from './RunPanel';

const t = ko.accounts.admin.opencode;
const fields = ['executable', 'config_file', 'credential_file', 'model'] as const;
/** The one help link of this screen: the guide's section on connecting OpenCode. */
const logins: OpenCodeLogin[] = ['managed', 'store', 'home'];

function formValues(settings: Settings): OpenCodeSettingsInput {
  const { executable, config_file, credential_file, model, opencode_login, opencode_data_dir } = settings;
  return { executable, config_file, credential_file, model, opencode_login, opencode_data_dir };
}

export function OpenCodeSettings({ api, onForbidden }: { api: Api; onForbidden: () => void }) {
  const id = useId();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [draft, setDraft] = useState<OpenCodeSettingsInput | null>(null);
  const [busy, setBusy] = useState<'save' | 'probe' | null>(null);
  const [error, setError] = useState<ErrorText | null>(null);
  const [saved, setSaved] = useState(false);
  const [loads, setLoads] = useState(0);
  // What the service found on its machine; a failed or absent reading shows nothing.
  const [found, setFound] = useState<OpenCodeDetection | null>(null);
  const [finds, setFinds] = useState(0);
  const [finding, setFinding] = useState(false);
  const editableSettings = settings?.editable === true;

  useEffect(() => {
    if (!editableSettings) return;
    const abort = new AbortController();
    setFinding(true);
    api.getOpenCodeDetection(abort.signal).then(result => {
      if (!abort.signal.aborted) setFound(result);
    }, () => {
      if (!abort.signal.aborted) setFound(null);
    }).finally(() => {
      if (!abort.signal.aborted) setFinding(false);
    });
    return () => abort.abort();
  }, [api, editableSettings, finds]);

  useEffect(() => {
    const abort = new AbortController();
    setError(null);
    api.getOpenCodeSettings(abort.signal).then(result => {
      if (abort.signal.aborted) return;
      setSettings(result);
      setDraft(formValues(result));
    }, cause => {
      if (abort.signal.aborted) return;
      const problem = describeError(cause);
      setError({ ...problem, message: `${t.loadFailed} ${problem.message}`, detail: null });
      if (cause instanceof ApiError && cause.status === 403) onForbidden();
    });
    return () => abort.abort();
  }, [api, loads, onForbidden]);

  if (!settings || !draft) {
    return error ? <LoadError error={error} onRetry={() => setLoads(n => n + 1)} retryLabel={ko.accounts.admin.reload} />
      : <Skeleton label={ko.accounts.admin.loading} shape="block" />;
  }

  const values = { executable: draft.executable.trim(), config_file: draft.config_file.trim(),
    credential_file: draft.credential_file.trim(), model: draft.model.trim(), opencode_login: draft.opencode_login,
    // The data directory belongs to the store mode alone.
    opencode_data_dir: draft.opencode_login === 'store' ? draft.opencode_data_dir.trim() : '' };
  const dirty = fields.some(field => values[field] !== settings[field])
    || values.opencode_login !== settings.opencode_login || values.opencode_data_dir !== settings.opencode_data_dir;
  const shared = settings.opencode_login !== 'managed';
  const authReason = (code: string) => code === 'model_auth_failed' && shared ? t.login.authFailed : t.reasons[code];
  const editable = settings.editable;
  const probeStatus = settings.probe === 'verified' ? t.verified : settings.probe === 'failed' ? t.failed : t.notProbed;
  const reason = settings.reason && Object.hasOwn(t.reasons, settings.reason) ? authReason(settings.reason) : null;
  async function change(operation: 'save' | 'probe') {
    if (busy || !editable || (operation === 'save' ? !dirty : dirty)) return;
    const invalidPath = operation === 'save' && fields.find(field => {
      const value = values[field];
      return field !== 'model' && value !== '' && !value.startsWith('/') && !value.startsWith('~/');
    });
    if (invalidPath) {
      setError({ message: t.badPath(t.fields[invalidPath].label), detail: null, requestId: null });
      return;
    }
    if (operation === 'save' && values.opencode_data_dir !== '' && !values.opencode_data_dir.startsWith('/') && !values.opencode_data_dir.startsWith('~/')) {
      setError({ message: t.badPath(t.login.dataDir.label), detail: null, requestId: null });
      return;
    }
    setBusy(operation);
    setError(null);
    setSaved(false);
    try {
      const result = operation === 'save' ? await api.putOpenCodeSettings(values) : await api.probeOpenCodeSettings();
      setSettings(result);
      setDraft(formValues(result));
      setSaved(operation === 'save');
    } catch (cause) {
      const problem = describeError(cause);
      const message = operation === 'save' ? t.saveFailed : t.probeFailed;
      const hint = cause instanceof ApiError && cause.reason && Object.hasOwn(t.reasons, cause.reason)
        ? authReason(cause.reason) : problem.message;
      setError({ ...problem, message: `${message} ${hint}`, detail: null });
      if (cause instanceof ApiError && cause.status === 403) onForbidden();
    } finally {
      setBusy(null);
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    void change('save');
  }

  const mt = t.models;
  function pickModel(modelId: string) {
    if (!modelId || !draft) return;
    // A model read from the default location is only usable once that file is the selected config file.
    // models_file is a path only when it starts with ~/; a file outside the service account's home arrives as a base name.
    const config_file = settings!.models_source === 'default_config' && draft.config_file.trim() === '' && settings!.models_file.startsWith('~/')
      ? settings!.models_file : draft.config_file;
    setDraft({ ...draft, config_file, model: modelId });
    setError(null);
    setSaved(false);
  }
  const ft = t.found;
  // Using a found item fills its field only; saving stays the administrator's action.
  function useFound(patch: Partial<OpenCodeSettingsInput>) {
    if (!draft) return;
    setDraft({ ...draft, ...patch });
    setError(null);
    setSaved(false);
  }
  const foundItem = (key: string, kind: string, what: string, note: string | null, inUse: boolean, onUse: (() => void) | null) =>
    <li key={key}><span className="small">{kind}</span>{what && <>{' '}<code className="model-name">{what}</code></>}{note && <span className="small"> · {note}</span>}{' '}
      {inUse ? <span className="small">{ft.inUse}</span>
        : onUse && <button type="button" disabled={busy !== null} aria-label={`${ft.use}: ${what || kind}`} onClick={onUse}>{ft.use}</button>}</li>;
  const foundRows = found ? [
    ...found.executables.map(e => foundItem(`exe-${e.path}`, ft.executable, e.path,
      [e.version ? ft.version(e.version) : null, ft.support[e.support]].filter(Boolean).join(' · '),
      draft.executable.trim() === e.path, () => useFound({ executable: e.path }))),
    ...(found.config_file.exists ? [foundItem('config', ft.configFile, found.config_file.path || found.config_file.name,
      found.config_file.models_error ? ft.unreadable : found.config_file.path ? ft.models(found.config_file.models.length) : ft.outsideHome,
      found.config_file.path !== '' && draft.config_file.trim() === found.config_file.path,
      found.config_file.path ? () => useFound({ config_file: found.config_file.path,
        ...(draft.model.trim() === '' && found.config_file.models.some(m => m.default) ? { model: found.config_file.models.find(m => m.default)!.id } : {}) }) : null)] : []),
    ...(found.login.store_found ? [foundItem('login', ft.login, '', null, draft.opencode_login !== 'managed',
      () => useFound({ opencode_login: 'store', opencode_data_dir: '' }))] : []),
  ] : [];
  const foundList = !editable || !found ? null : <div className="opencode-found">
    {foundRows.length > 0 ? <ul aria-label={ft.label}>{foundRows}</ul>
      : <p className="small">{ft.none}</p>}
    <button type="button" disabled={finding || busy !== null} onClick={() => setFinds(n => n + 1)}>{finding ? ft.refreshing : ft.refresh}</button>
  </div>;
  const picked = settings.models.some(m => m.id === draft.model.trim()) ? draft.model.trim() : '';
  const hasList = !settings.models_error && settings.models.length > 0;
  const modelList = <div className="field">
    {hasList ? <label htmlFor={`${id}-registered`}>{mt.label}</label> : <span className="label">{mt.label}</span>}
    {settings.models_error ? <p className="small" role="status">{mt.error}</p>
      : settings.models.length === 0 ? <p className="small">{mt.empty}</p>
      : <select id={`${id}-registered`} value={picked} disabled={!editable || busy !== null}
          aria-describedby={`${id}-registered-help`} onChange={event => pickModel(event.target.value)}>
          <option value="">{mt.placeholder}</option>
          {settings.models.map(m => {
            const text = `${m.name} · ${m.provider} · ${m.id}${m.default ? ` ${mt.defaultMark}` : ''}`;
            return <option key={m.id} value={m.id} title={text}>{shorten(text)}</option>;
          })}
        </select>}
    <small className="small" id={`${id}-registered-help`}>{mt.help}</small>
    {settings.models_truncated && !settings.models_error && <small className="small" role="status">{mt.truncated}</small>}
    {settings.models_source === 'default_config' && settings.models_file && !settings.models_error
      && <small className="small model-name">{settings.models_file.startsWith('~/') ? mt.fromDefault(settings.models_file) : mt.fromElsewhere(settings.models_file)}</small>}
  </div>;

  // On a desktop window the connection state and what was found sit in a column left of the form
  // (DOM order = reading order); below 1000px they stay above it.
  return <div className="form-with-side">
    <div>
    <div aria-live="polite">
      <p><strong>{settings.configured ? t.configured : t.notConfigured}</strong>{` · ${probeStatus}`}</p>
      {settings.effective_model && <p className="small">{t.effectiveModel} <code className="model-name" title={settings.effective_model}>{settings.effective_model}</code></p>}
      {settings.probe === 'failed' && (settings.provider_status !== null || settings.provider_error !== null) &&
        <p className="small">{t.providerAnswer(settings.provider_status, settings.provider_error)}</p>}
      {settings.probe === 'failed' ? <p className="small">{reason ?? t.failureHint}</p>
        : !settings.configured && editable && <p className="small">{reason ?? t.configureHint}</p>}
      {settings.settings_error && <p className="small"><code>{settings.settings_error}</code></p>}
    </div>
    {!editable && <p className="notice">{t.readOnly}</p>}
    {foundList}
    </div>
    <form className="opencode-form form-grid" onSubmit={submit} aria-describedby={`${id}-defaults`}>
      <p id={`${id}-defaults`} className="small">{t.defaults} {t.defaultsEmpty}</p>
      {fields.map(field => <Fragment key={field}>{field === 'model' && modelList}<div className="field">
        <label htmlFor={`${id}-${field}`}>{t.fields[field].label}</label>
        <input id={`${id}-${field}`} type="text" value={draft[field]} disabled={!editable || busy !== null}
          autoComplete="off" spellCheck={false} aria-describedby={`${id}-${field}-help`}
          onChange={event => { setDraft({ ...draft, [field]: event.target.value }); setError(null); setSaved(false); }} />
        <small className="small" id={`${id}-${field}-help`}>{t.fields[field].help}</small>
      </div></Fragment>)}
      <div className="field">
        <label htmlFor={`${id}-login`}>{t.login.label}</label>
        <select id={`${id}-login`} value={draft.opencode_login} disabled={!editable || busy !== null}
          aria-describedby={`${id}-login-help`}
          onChange={event => { setDraft({ ...draft, opencode_login: event.target.value as OpenCodeLogin }); setError(null); setSaved(false); }}>
          {logins.map(mode => <option key={mode} value={mode} title={t.login.help[mode]}>{t.login.options[mode]}</option>)}
        </select>
        <small className="small" id={`${id}-login-help`}>{t.login.help[draft.opencode_login]}</small>
      </div>
      {draft.opencode_login === 'store' && <div className="field">
        <label htmlFor={`${id}-data-dir`}>{t.login.dataDir.label}</label>
        <input id={`${id}-data-dir`} type="text" value={draft.opencode_data_dir} disabled={!editable || busy !== null}
          autoComplete="off" spellCheck={false} aria-describedby={`${id}-data-dir-help`}
          onChange={event => { setDraft({ ...draft, opencode_data_dir: event.target.value }); setError(null); setSaved(false); }} />
        <small className="small" id={`${id}-data-dir-help`}>{t.login.dataDir.help}</small>
      </div>}
      <div className="actions">
        <button type="submit" className="primary" disabled={!editable || !dirty || busy !== null}>{busy === 'save' ? t.saving : t.save}</button>
        <button type="button" disabled={!editable || dirty || busy !== null} aria-describedby={`${id}-probe-help`}
          onClick={() => void change('probe')}>{busy === 'probe' ? t.probing : t.probe}</button>
      </div>
      <p id={`${id}-probe-help`} className="small">{dirty ? t.unsaved : t.probeHelp}</p>
      {saved && <p role="status">{t.saved}</p>}
      {error && <ErrorNote error={error} />}
    </form>
  </div>;
}

/** A long option text cut for the list; the full text stays in the option's title. */
function shorten(text: string): string {
  const chars = Array.from(text);
  return chars.length > 90 ? `${chars.slice(0, 89).join('')}…` : text;
}
