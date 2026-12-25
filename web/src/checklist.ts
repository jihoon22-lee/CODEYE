// The checklist and the run recipes a project keeps between analyses (docs/API.md#점검-목록): the
// newest revision as the server answers it, and a person's changes to it before they are saved.

export const CHECK_KINDS = ['feature', 'screen', 'api', 'command', 'risky_code'] as const;
export const COMMANDS = ['install', 'build', 'test', 'start', 'ready_check', 'stop'] as const;
export const NAME_LISTS = ['settings', 'services'] as const;
export type RecipeField = (typeof COMMANDS)[number] | (typeof NAME_LISTS)[number];

export type ChecklistItem = { id: string; kind: string; name: string; how_to_check: string; location: string; origin: string; edited: boolean; missing: string };
export type RemovedItem = ChecklistItem & { reason: string; removed_by: string };
export type FailedCommand = { field: string; command: string; exit_code: number | null; note: string };
export type Recipe = Record<(typeof COMMANDS)[number], string> & Record<(typeof NAME_LISTS)[number], string[]> & {
  component_id: string; origin: string; change: { fields: string[]; failed: FailedCommand[] } | null;
};
export type CheckedItem = { id: string; level: string; test: string; errors: string; security: string; app: string; problems: number };
export type ProjectChecklist = {
  // 0: nothing saved yet.
  revision: number;
  created_at: string | null;
  author: { kind: string; run_id: string | null; user_id: string | null; name: string } | null;
  items: ChecklistItem[];
  removed: RemovedItem[];
  recipes: Recipe[];
  last_analysis: { run_id: string; items: CheckedItem[] } | null;
};
export type ChecklistFault = { field: string; reason: string };
export type ChecklistEdit = {
  revision: number;
  items: { id?: string; kind: string; name: string; how_to_check: string }[];
  removed: { id: string; reason: string }[];
  recipes: Omit<Recipe, 'origin' | 'change'>[];
};

type Fields = Record<string, unknown>;
const record = (v: unknown): Fields => {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new TypeError('object');
  return v as Fields;
};
const text = (v: unknown): string => {
  if (typeof v !== 'string') throw new TypeError('string');
  return v;
};
const optional = (v: unknown): string | null => (v === null ? null : text(v));
const whole = (v: unknown): number => {
  if (typeof v !== 'number' || !Number.isInteger(v)) throw new TypeError('integer');
  return v;
};
const list = <T>(v: unknown, parse: (x: Fields) => T): T[] => {
  if (!Array.isArray(v)) throw new TypeError('array');
  return v.map(x => parse(record(x)));
};
const texts = (v: unknown): string[] => {
  if (!Array.isArray(v)) throw new TypeError('array');
  return v.map(text);
};

const parseItem = (x: Fields): ChecklistItem => ({
  id: text(x.id), kind: text(x.kind), name: text(x.name), how_to_check: text(x.how_to_check), location: text(x.location),
  origin: text(x.origin), edited: x.edited === true, missing: text(x.missing),
});

const parseRecipe = (x: Fields): Recipe => {
  const change = x.change === null ? null : record(x.change);
  return {
    component_id: text(x.component_id), install: text(x.install), build: text(x.build), test: text(x.test), start: text(x.start),
    ready_check: text(x.ready_check), stop: text(x.stop), settings: texts(x.settings), services: texts(x.services), origin: text(x.origin),
    change: change && {
      fields: texts(change.fields),
      failed: list(change.failed, f => ({ field: text(f.field), command: text(f.command), exit_code: f.exit_code === null ? null : whole(f.exit_code), note: text(f.note) })),
    },
  };
};

export function parseChecklist(value: unknown): ProjectChecklist {
  const v = record(value);
  const author = v.author === null ? null : record(v.author);
  const last = v.last_analysis === null ? null : record(v.last_analysis);
  return {
    revision: whole(v.revision),
    created_at: optional(v.created_at),
    author: author && { kind: text(author.kind), run_id: optional(author.run_id), user_id: optional(author.user_id), name: text(author.name) },
    items: list(v.items, parseItem),
    removed: list(v.removed, x => ({ ...parseItem(x), reason: text(x.reason), removed_by: text(x.removed_by) })),
    recipes: list(v.recipes, parseRecipe),
    last_analysis: last && {
      run_id: text(last.run_id),
      items: list(last.items, x => ({ id: text(x.id), level: text(x.level), test: text(x.test), errors: text(x.errors), security: text(x.security), app: text(x.app), problems: whole(x.problems) })),
    },
  };
}

// The refused parts a 422 names in its details; anything else is no fault.
export function parseFaults(value: unknown): ChecklistFault[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(x => {
    const f = typeof x === 'object' && x !== null ? x as Fields : {};
    return typeof f.field === 'string' && typeof f.reason === 'string' ? [{ field: f.field, reason: f.reason }] : [];
  });
}

// An item on the screen. saved is as it was read (null: written here), out that it is taken out of
// the list; an item keeps its place however often it is taken out and put back.
export type DraftItem = { key: string; saved: ChecklistItem | RemovedItem | null; kind: string; name: string; how: string; out: boolean; reason: string };
// A recipe on the screen. The names are written one to a line.
export type DraftRecipe = { saved: Recipe; text: Record<RecipeField, string> };
export type Draft = { items: DraftItem[]; recipes: DraftRecipe[] };

const lines = (names: string[]) => names.join('\n');

export function draftOf(c: ProjectChecklist): Draft {
  const item = (x: ChecklistItem, out: boolean, reason: string): DraftItem => ({ key: x.id, saved: x, kind: x.kind, name: x.name, how: x.how_to_check, out, reason });
  return {
    items: [...c.items.map(x => item(x, false, '')), ...c.removed.map(x => item(x, true, x.reason))],
    recipes: c.recipes.map(r => ({ saved: r, text: { install: r.install, build: r.build, test: r.test, start: r.start, ready_check: r.ready_check, stop: r.stop, settings: lines(r.settings), services: lines(r.services) } })),
  };
}

// The server keeps the submitted item order and assigns IDs to additions.
// Use that order only to pair new IDs. All subsequent changes follow stable
// keys, even if rows were added, removed or restored while the PUT ran.
export function afterSave(stored: ProjectChecklist, sent: Draft, current: Draft): Draft {
  const next = draftOf(stored);
  const submitted = sent.items.filter(x => !x.out);
  const old = new Map(sent.items.map(x => [x.saved?.id ?? x.key, x]));
  const now = new Map(current.items.map(x => [x.key, x]));
  next.items = next.items.map((base, i) => {
    const before = old.get(base.key) ?? submitted[i];
    if (!before) return base;
    const item = now.get(before.key);
    // A newly added item may already have been removed on screen. It now
    // has a server ID, so it needs an explicit removal in the next save.
    if (!item) return { ...base, out: true, reason: '' };
    const merged = { ...base, key: item.key };
    for (const field of ['name', 'how', 'kind', 'reason'] as const) {
      if (item[field] !== before[field]) merged[field] = item[field];
    }
    if (item.out !== before.out) merged.out = item.out;
    return merged;
  });
  const sentKeys = new Set(sent.items.map(x => x.key));
  next.items.push(...current.items.filter(x => !sentKeys.has(x.key)));
  const byComponent = new Map(current.recipes.map(x => [x.saved.component_id, x]));
  const sentRecipes = new Map(sent.recipes.map(x => [x.saved.component_id, x]));
  for (const r of next.recipes) {
    const before = sentRecipes.get(r.saved.component_id);
    const latest = byComponent.get(r.saved.component_id);
    if (before && latest) for (const field of [...COMMANDS, ...NAME_LISTS]) {
      if (before.text[field] !== latest.text[field]) r.text[field] = latest.text[field];
    }
  }
  return next;
}

export const wasRemoved = (x: DraftItem): boolean => x.saved !== null && 'removed_by' in x.saved;

function names({ saved, text }: DraftRecipe, field: (typeof NAME_LISTS)[number]): string[] {
  return text[field] === lines(saved[field]) ? saved[field] : text[field].split('\n').map(s => s.trim()).filter(Boolean);
}

// The whole list as it is sent. A list of names nobody touched goes back as it came.
export function editOf(revision: number, d: Draft): ChecklistEdit {
  return {
    revision,
    items: d.items.filter(x => !x.out).map(x => ({ ...(x.saved ? { id: x.saved.id } : {}), kind: x.kind, name: x.name, how_to_check: x.how })),
    removed: d.items.filter(x => x.out && x.saved).map(x => ({ id: x.saved!.id, reason: x.reason })),
    recipes: d.recipes.map(r => {
      const { saved, text: t } = r;
      return { component_id: saved.component_id, install: t.install, build: t.build, test: t.test, start: t.start, ready_check: t.ready_check, stop: t.stop, settings: names(r, 'settings'), services: names(r, 'services') };
    }),
  };
}

// Compare the two ordered sequences editOf sends, without constructing a
// second draft or serializing the entire checklist on every keystroke.
export function changed(c: ProjectChecklist, d: Draft): boolean {
  let active = 0;
  let removed = 0;
  for (const x of d.items) {
    if (x.out) {
      if (!x.saved) continue;
      const old = c.removed[removed++];
      if (!old || old.id !== x.saved.id || old.reason !== x.reason) return true;
    } else {
      const old = c.items[active++];
      if (!old || old.id !== x.saved?.id || old.kind !== x.kind || old.name !== x.name || old.how_to_check !== x.how) return true;
    }
  }
  if (active !== c.items.length || removed !== c.removed.length || d.recipes.length !== c.recipes.length) return true;
  return d.recipes.some((r, i) => {
    const old = c.recipes[i]!;
    if (old.component_id !== r.saved.component_id || COMMANDS.some(f => r.text[f] !== old[f])) return true;
    return NAME_LISTS.some(f => {
      const list = names(r, f);
      return list.length !== old[f].length || list.some((name, j) => name !== old[f][j]);
    });
  });
}

// Where a refused part stands on the screen: the item or the component and its field. The server
// counts the items and the removed ones as they were sent, and names an item it missed by its id.
export type FaultPlace = { item: DraftItem | null; recipe: DraftRecipe | null; field: string | null };

export function placeOf(field: string, d: Draft): FaultPlace {
  const at = /^(items|removed|recipes)\[(\d+)\](?:\.(\w+))?/.exec(field);
  if (!at) return { item: d.items.find(x => x.saved?.id === field) ?? null, recipe: null, field: null };
  const [, where, n, name] = at;
  const from = where === 'items' ? d.items.filter(x => !x.out) : d.items.filter(x => x.out && x.saved);
  return {
    item: where === 'recipes' ? null : from[Number(n)] ?? null,
    recipe: where === 'recipes' ? d.recipes[Number(n)] ?? null : null,
    field: name ?? null,
  };
}
