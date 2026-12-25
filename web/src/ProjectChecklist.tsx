import { Fragment, memo, useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { ApiError, type Api, type Project } from './api';
import {
  CHECK_KINDS, COMMANDS, NAME_LISTS, afterSave, changed, draftOf, editOf, placeOf, wasRemoved,
  type CheckedItem, type ChecklistFault, type Draft, type DraftItem, type DraftRecipe, type ProjectChecklist as Checklist, type RecipeField, type RemovedItem,
} from './checklist';
import { describeError, formatInstant, type ErrorText } from './format';
import { HelpLink } from './HelpLink';
import { ErrorNote, LoadError, Skeleton } from './LoadState';
import { analysisKo } from './locales/analysis-ko';
import { checklistKo as t } from './locales/checklist-ko';
import { ko } from './locales/ko';
import './checklist.css';

// The checklist and the run recipes a project keeps between analyses (docs/GUIDE.md#점검-목록).
// Whoever may change the project's settings changes any number of items and recipes on the screen
// and saves them at once; an item taken out or put back stays where it was until then.

const words = analysisKo.implementation;
const of = (labels: Record<string, string>, raw: string) => (Object.hasOwn(labels, raw) ? labels[raw]! : raw);
const FIELDS: readonly RecipeField[] = [...COMMANDS, ...NAME_LISTS];
const TONES: Record<string, string> = { works: 'tone-ok', broken: 'tone-bad' };
const named = (x: DraftItem) => x.saved?.name ?? x.name;

type Problem = { kind: 'faults'; faults: ChecklistFault[] } | { kind: 'conflict'; kept?: boolean } | { kind: 'other'; error: ErrorText };

export function ProjectChecklist({ api, project, runHref, onForbidden }: { api: Api; project: Project; runHref: (runId: string) => string; onForbidden: () => void }) {
  const [read, setRead] = useState<Checklist | null>(null);
  const [draft, setDraft] = useState<Draft>({ items: [], recipes: [] });
  const [editing, setEditing] = useState<ReadonlySet<string>>(new Set());
  const [loadError, setLoadError] = useState<ErrorText | null>(null);
  const [loads, setLoads] = useState(0);
  const [busy, setBusy] = useState<'save' | 'reload' | null>(null);
  const [saved, setSaved] = useState(false);
  const [problem, setProblem] = useState<Problem | null>(null);
  const added = useRef(0);
  const latest = useRef(draft);
  const manage = project.can_manage;

  function show(next: Checklist) {
    setRead(next);
    latest.current = draftOf(next);
    setDraft(latest.current);
    setEditing(new Set());
    setLoadError(null);
    setSaved(false);
    setProblem(null);
  }

  useEffect(() => {
    const abort = new AbortController();
    // The user agreed to discard only the edits present when they asked
    // for a new revision. Never apply changes on top of an unknown base.
    const requested = latest.current;
    api.getChecklist(project.id, abort.signal).then(next => {
      if (abort.signal.aborted) return;
      setBusy(null);
      if (latest.current === requested) show(next);
      else setProblem({ kind: 'conflict', kept: true });
    }, e => {
      if (abort.signal.aborted) return;
      setBusy(null);
      setLoadError(describeError(e));
    });
    return () => abort.abort();
  }, [api, project.id, loads]);

  // Stable callbacks let unaffected rows skip rendering. Every change,
  // including one made while a save is pending, starts with the latest draft.
  const change = useCallback((next: Draft) => {
    latest.current = next;
    setDraft(next);
    setSaved(false);
    setProblem(prev => prev?.kind === 'conflict' ? prev : null);
  }, []);
  const setItem = useCallback((key: string, part: Partial<DraftItem> | null) => {
    const d = latest.current;
    const items = part === null ? d.items.filter(x => x.key !== key) : d.items.map(x => x.key === key ? { ...x, ...part } : x);
    change({ ...d, items });
  }, [change]);
  const setRecipe = useCallback((at: number, field: RecipeField, text: string) => {
    const d = latest.current;
    change({ ...d, recipes: d.recipes.map((r, i) => i === at ? { ...r, text: { ...r.text, [field]: text } } : r) });
  }, [change]);
  const startEditing = useCallback((key: string) => setEditing(prev => new Set([...prev, key])), []);
  const checked = useMemo(() => new Map((read?.last_analysis?.items ?? []).map(x => [x.id, x])), [read]);

  function reload() {
    if (busy) return;
    setBusy('reload');
    setLoadError(null);
    setLoads(n => n + 1);
  }
  if (!read) {
    return <section className="panel" aria-labelledby="checklist-title">
      <Head />
      {loadError ? <LoadError error={loadError} prefix={t.loadFailed} onRetry={reload} retryLabel={t.reload} /> : <Skeleton label={t.loading} shape="rows" />}
    </section>;
  }

  const dirty = changed(read, draft);
  const refused = problem?.kind === 'faults' ? problem.faults.map(f => ({ ...placeOf(f.field, draft), reason: f.reason })) : [];
  const invalid = new Map<DraftItem | DraftRecipe, Set<string>>();
  for (const f of refused) {
    const row = f.item ?? f.recipe;
    if (!row || !f.field) continue;
    const fields = invalid.get(row) ?? new Set<string>();
    fields.add(f.field);
    invalid.set(row, fields);
  }

  async function save() {
    if (busy || !read) return;
    setBusy('save');
    setLoadError(null);
    setProblem(null);
    try {
      const stored = await api.saveChecklist(project.id, editOf(read.revision, draft));
      if (latest.current === draft) show(stored);
      else {
        setRead(stored);
        change(afterSave(stored, draft, latest.current));
      }
      setSaved(true);
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setProblem({ kind: 'conflict' });
      else if (e instanceof ApiError && e.faults.length > 0 && latest.current === draft) setProblem({ kind: 'faults', faults: e.faults });
      else setProblem({ kind: 'other', error: describeError(e) });
      if (e instanceof ApiError && e.status === 403) onForbidden();
    } finally {
      setBusy(null);
    }
  }

  const row = (x: DraftItem) => <Item key={x.key} item={x} checked={checked.get(x.saved?.id ?? x.key)} manage={manage}
    editing={editing.has(x.key)} invalid={invalid.get(x)} startEditing={startEditing} setItem={setItem} />;
  const groups = new Map<string, DraftItem[]>(CHECK_KINDS.map(kind => [kind, []]));
  const removed: DraftItem[] = [];
  for (const x of draft.items) {
    if (wasRemoved(x)) removed.push(x);
    else {
      const group = groups.get(x.kind);
      if (group) group.push(x);
      else groups.set(x.kind, [x]);
    }
  }

  return <section className="panel checklist" aria-labelledby="checklist-title">
    <Head />
    <p className="small">{t.intro}</p>
    {read.created_at && <p className="small">
      {t.savedBy(formatInstant(read.created_at), read.author?.kind === 'user' ? read.author.name || t.byPerson : t.byAnalysis)}
      {read.last_analysis && <> · <a href={runHref(read.last_analysis.run_id)}>{t.lastAnalysis}</a></>}
    </p>}
    {!manage && <p className="small">{ko.improve.needsManager}</p>}
    {read.revision === 0 ? <p>{t.empty}</p> : removed.length === draft.items.length && <p>{t.noItems}</p>}
    {manage && <AddItem onAdd={x => change({ ...draft, items: [...draft.items, { ...x, key: `new ${++added.current}`, saved: null, out: false, reason: '' }] })} />}
    {Array.from(groups, ([kind, items]) => items.length > 0 && <Fragment key={kind}>
      <h3>{t.group(of(words.kinds, kind), items.filter(x => !x.out).length)}</h3>
      <ul className="plain checklist-items">{items.map(row)}</ul>
    </Fragment>)}
    {removed.length > 0 && <Removed items={removed} row={row} />}
    <h3>{t.recipes}</h3>
    {draft.recipes.length === 0 ? <p className="small">{t.noRecipes}</p> : <p className="small">{t.recipesIntro}</p>}
    {draft.recipes.map((r, i) => <RecipeView key={r.saved.component_id} recipe={r} index={i} manage={manage}
      editing={editing.has(`recipe ${r.saved.component_id}`)} invalid={invalid.get(r)} startEditing={startEditing} setRecipe={setRecipe} />)}
    {manage && (dirty || saved || problem) && <div className="checklist-save">
      {problem?.kind === 'conflict' && <div role="alert" className="error"><p>{problem.kept ? t.keptDuringReload : t.conflict}</p>
        <button type="button" onClick={reload} disabled={!!busy} aria-busy={busy === 'reload'}>{busy === 'reload' ? t.loading : t.readNewest}</button></div>}
      {problem?.kind === 'faults' && <div role="alert" className="error"><p>{t.refused}</p>
        <ul>{refused.map((f, i) => <li key={i}>{t.fault(f.item ? named(f.item) : f.recipe ? f.recipe.saved.component_id : t.wholeList, fieldLabel(f), of(t.faults, f.reason))}</li>)}</ul></div>}
      {problem?.kind === 'other' && <ErrorNote error={problem.error} />}
      {loadError && <ErrorNote error={loadError} />}
      <div role="status">{saved && !dirty ? t.saved : ''}</div>
      {dirty && <div className="actions">
        <button type="button" className="primary" onClick={() => void save()} disabled={!!busy} aria-busy={busy === 'save'}>{busy === 'save' ? t.saving : t.save}</button>
        <button type="button" onClick={() => show(read)} disabled={!!busy}>{t.discard}</button>
        <span className="small">{t.unsaved}</span>
      </div>}
    </div>}
  </section>;
}

function Head() {
  return <div className="page-head"><h2 id="checklist-title">{t.title}</h2><HelpLink href={ko.help.checklist} /></div>;
}

const ITEM_FIELDS: Record<string, string> = { kind: t.kind, name: t.name, how_to_check: t.how, reason: t.reason };
function fieldLabel(f: { item: DraftItem | null; recipe: DraftRecipe | null; field: string | null }): string | null {
  if (f.field === null) return null;
  const labels: Record<string, string> = f.recipe ? t.fields : ITEM_FIELDS;
  return Object.hasOwn(labels, f.field) ? labels[f.field]! : null;
}

function Removed({ items, row }: { items: DraftItem[]; row: (x: DraftItem) => React.ReactNode }) {
  const [open, setOpen] = useState(false);
  return <details className="disclosure" onToggle={e => setOpen(e.currentTarget.open)}>
    <summary>{t.removed(items.length)}</summary>
    {open && <>
      <p className="small">{t.removedIntro}</p>
      <ul className="plain checklist-items">{items.map(row)}</ul>
    </>}
  </details>;
}

type Editing = { manage: boolean; editing: boolean; invalid: ReadonlySet<string> | undefined; startEditing: (key: string) => void };

const Item = memo(function Item({ item: x, checked, manage, editing, invalid, startEditing, setItem }: Editing & {
  item: DraftItem; checked: CheckedItem | undefined; setItem: (key: string, part: Partial<DraftItem> | null) => void;
}) {
  const onEdit = () => startEditing(x.key);
  const onChange = (part: Partial<DraftItem>) => setItem(x.key, part);
  const onRemove = () => setItem(x.key, x.saved ? { out: true } : null);
  const bad = (field: string) => invalid?.has(field) || undefined;
  const name = named(x);
  const was = wasRemoved(x) ? x.saved as RemovedItem : null;
  const mark = !x.saved ? t.fresh : x.saved.origin === 'user' ? t.added : x.saved.edited ? t.edited : null;
  return <li aria-label={name} data-out={x.out || undefined}>
    <div className="checklist-item">
      <div>
        {editing && !x.out ? <>
          <Field label={t.name} value={x.name} invalid={bad('name')} focus onChange={text => onChange({ name: text })} />
          <Field label={t.how} value={x.how} invalid={bad('how_to_check')} onChange={text => onChange({ how: text })} />
        </> : <>
          <p className="checklist-name"><strong>{x.name}</strong> {checked && !x.out && <span className={`badge ${TONES[checked.level] ?? 'tone-neutral'}`}>{of(words.level, checked.level)}</span>} {mark && <span className="small">{mark}</span>}</p>
          <p>{x.how}</p>
        </>}
        {x.saved?.location ? <p className="small"><code>{x.saved.location}</code></p> : !x.out && !x.saved?.missing && <p className="small">{t.noPlace}</p>}
        {x.saved?.missing && !x.out && <p className="small checklist-missing">{t.missing(x.saved.missing)}</p>}
        {checked && !x.out && <p className="small">{[
          checked.test === 'no_test' ? words.testResult.no_test : `${t.results.test} ${of(words.testResult, checked.test)}`,
          `${t.results.errors} ${of(words.review, checked.errors)}`,
          `${t.results.security} ${of(words.review, checked.security)}`,
          `${t.results.app} ${of(words.appResult, checked.app)}`,
          ...(checked.problems > 0 ? [t.problems(checked.problems)] : []),
        ].join(' · ')}</p>}
        {x.out && was && <>
          {was.reason !== '' && <p className="small">{t.removedBecause(was.reason)}</p>}
          {was.removed_by === 'analysis' && <p className="small">{t.removedByAnalysis}</p>}
        </>}
        {x.out && !was && <Field label={t.reason} value={x.reason} invalid={bad('reason')} focus onChange={text => onChange({ reason: text })} />}
      </div>
      {manage && <div className="actions">
        {x.out ? <button type="button" className="small-button" aria-label={t.restore(name)} onClick={() => onChange({ out: false, reason: was?.reason ?? '' })}>{t.restoreShort}</button> : <>
          {!editing && <button type="button" className="small-button" aria-label={t.edit(name)} onClick={onEdit}>{t.editShort}</button>}
          <button type="button" className="small-button" aria-label={t.remove(name)} onClick={onRemove}>{t.removeShort}</button>
        </>}
      </div>}
    </div>
  </li>;
});

const RecipeView = memo(function RecipeView({ recipe: { saved, text }, index, manage, editing, invalid, startEditing, setRecipe }: Editing & {
  recipe: DraftRecipe; index: number; setRecipe: (at: number, field: RecipeField, text: string) => void;
}) {
  const onEdit = () => startEditing(`recipe ${saved.component_id}`);
  const onChange = (field: RecipeField, text: string) => setRecipe(index, field, text);
  const bad = (field: string) => invalid?.has(field) || undefined;
  const id = useId();
  const change = saved.change;
  return <div role="group" aria-labelledby={id} className="checklist-recipe">
    <div className="checklist-item">
      <h4 id={id}>{saved.component_id}</h4>
      {manage && !editing && <div className="actions"><button type="button" className="small-button" aria-label={t.edit(saved.component_id)} onClick={onEdit}>{t.editShort}</button></div>}
    </div>
    {saved.origin === 'user' && <p className="small">{t.recipeByUser}</p>}
    {change && <div className="small">
      <p>{t.changed(change.fields.map(f => recipeField(f)).join(', '))}</p>
      <ul>{change.failed.map((f, i) => <li key={i}><code>{f.command}</code> {t.failed(f.exit_code)}{f.note !== '' && ` · ${f.note}`}</li>)}</ul>
    </div>}
    {editing ? <div className="form-grid">{FIELDS.map((field, i) => <Field key={field} label={t.fields[field]} value={text[field]} invalid={bad(field)} focus={i === 0} code onChange={value => onChange(field, value)} />)}</div>
      : <dl>{FIELDS.filter(field => text[field] !== '').map(field => <Fragment key={field}>
        <dt>{recipeField(field)}</dt><dd>{field === 'settings' || field === 'services' ? text[field].split('\n').join(', ') : <code>{text[field]}</code>}</dd>
      </Fragment>)}</dl>}
  </div>;
});

const recipeField = (field: string) => (field === 'settings' ? t.settings : field === 'services' ? t.services : of(t.fields, field));

// One line that grows with its text: a command or a sentence may hold a line break, which an input
// would drop.
function Field({ label, value, invalid, focus = false, code = false, onChange }: { label: string; value: string; invalid: true | undefined; focus?: boolean; code?: boolean; onChange: (text: string) => void }) {
  const id = useId();
  return <div className="field"><label htmlFor={id}>{label}</label>
    <textarea id={id} rows={Math.max(1, value.split('\n').length)} value={value} aria-invalid={invalid} autoFocus={focus} spellCheck={!code} className={code ? 'code' : undefined} onChange={e => onChange(e.target.value)} />
  </div>;
}

function AddItem({ onAdd }: { onAdd: (item: { kind: string; name: string; how: string }) => void }) {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<string>(CHECK_KINDS[0]);
  const [name, setName] = useState('');
  const [how, setHow] = useState('');
  const opener = useRef<HTMLButtonElement>(null);
  function close() {
    setOpen(false);
    setName('');
    setHow('');
    opener.current?.focus();
  }
  function submit(e: FormEvent) {
    e.preventDefault();
    if (name.trim() === '' || how.trim() === '') return;
    onAdd({ kind, name: name.trim(), how: how.trim() });
    close();
  }
  return <>
    <div className="actions"><button type="button" ref={opener} aria-expanded={open} onClick={() => (open ? close() : setOpen(true))}>{t.add}</button></div>
    {open && <form className="checklist-add" aria-label={t.add} onSubmit={submit} noValidate>
      <label className="field">{t.kind}
        <select value={kind} autoFocus onChange={e => setKind(e.target.value)}>{CHECK_KINDS.map(x => <option key={x} value={x}>{of(words.kinds, x)}</option>)}</select>
      </label>
      <Field label={t.name} value={name} invalid={undefined} onChange={setName} />
      <Field label={t.how} value={how} invalid={undefined} onChange={setHow} />
      <div className="actions">
        <button type="submit" disabled={name.trim() === '' || how.trim() === ''}>{t.addNow}</button>
        <button type="button" onClick={close}>{t.cancel}</button>
      </div>
    </form>}
  </>;
}
