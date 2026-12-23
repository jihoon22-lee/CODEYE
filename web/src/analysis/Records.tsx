import type { ReactNode } from 'react';
import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { Table } from '../ReportSections';
import { CommandRefs } from './Commands';
import { ResultState, stageTitle, useAnalysis } from './context';
import type { Lines, RecordRow } from './model';
import { Place } from './Problems';
import { ProblemLinks } from './Promises';

// The order the fields of a known list are read in (schemas/analysis-result.schema.json). A field
// not named here follows them, so nothing a stage recorded is left out; id and checklist_id only
// name the row for the platform.
const COLUMNS: Record<string, string[]> = {
  languages: ['name', 'version', 'location'],
  components: ['id', 'kind', 'role', 'path'],
  entry_points: ['id', 'component_id', 'note', 'location'],
  applicability: ['stage', 'applies', 'reason', 'locations'],
  files: ['path', 'result', 'note'],
  steps: ['purpose', 'result', 'note', 'command_id'],
  blockers: ['title', 'reason', 'unblock', 'evidence'],
  cleared: ['title', 'result', 'reason', 'evidence'],
  tools: ['name', 'result', 'note', 'evidence'],
  judgements: ['verdict', 'reason', 'problem_id', 'finding_ids'],
  modules: ['id', 'role', 'location'],
  flows: ['id', 'description', 'locations'],
  comparisons: ['subject', 'result', 'note', 'locations', 'problem_ids'],
  risks: ['kind', 'reason', 'locations'],
  removed: ['id', 'reason'],
  suites: ['name', 'result', 'passed', 'failed', 'skipped', 'note', 'command_id'],
  measurements: ['target', 'concurrency', 'requests', 'failures', 'requests_per_second', 'p50_ms', 'p95_ms', 'note', 'command_id'],
  concurrent_checks: ['action', 'result', 'expected', 'actual', 'note', 'evidence', 'problem_ids'],
  restart_checks: ['stored', 'result', 'note', 'evidence', 'problem_ids'],
};
const ROW_NAMES = new Set(['id', 'checklist_id']);

function columns(name: string, rows: RecordRow[]): string[] {
  const used = new Set(rows.flatMap(row => Object.keys(row).filter(k => row[k] !== undefined && row[k] !== '' && !(Array.isArray(row[k]) && (row[k] as unknown[]).length === 0))));
  if (!Object.hasOwn(COLUMNS, name)) return [...used].sort((a, b) => Number(b === 'id') - Number(a === 'id'));
  const known = COLUMNS[name]!;
  return [...known.filter(k => used.has(k)), ...[...used].filter(k => !known.includes(k) && !ROW_NAMES.has(k))];
}

// "app/main.py:14" or "app/main.py:14-20", as the stages write a place.
export function parsePlace(value: unknown): Lines | null {
  if (typeof value === 'object' && value !== null) {
    const l = value as Record<string, unknown>;
    return typeof l.path === 'string' && typeof l.start_line === 'number' && typeof l.end_line === 'number' ? { path: l.path, start: l.start_line, end: l.end_line } : null;
  }
  const m = typeof value === 'string' ? /^(.+):([1-9][0-9]*)(?:-([1-9][0-9]*))?$/.exec(value) : null;
  return m && { path: m[1]!, start: Number(m[2]), end: Number(m[3] ?? m[2]) };
}

function Value({ field, value }: { field: string; value: unknown }): ReactNode {
  const { analysis } = useAnalysis();
  const items = Array.isArray(value) ? value : [value];
  if (value === undefined || value === null || value === '') return '—';
  if (field === 'command_id' || field === 'evidence' || field === 'commands') return <CommandRefs ids={items.map(String)} />;
  if (field === 'problem_id' || field === 'problem_ids') return <ProblemLinks ids={items.map(id => `problem_${String(id)}`)} />;
  if (field === 'location' || field === 'locations') return <ul className="an-places">{items.map((x, i) => {
    const at = parsePlace(x);
    return <li key={i}>{at ? <Place at={at} /> : String(x)}</li>;
  })}</ul>;
  if (field === 'stage') return stageTitle(String(value));
  if (field === 'checklist_id') return analysis.checklist.find(c => c.id === value)?.name ?? String(value);
  if (field === 'path') return <code>{String(value)}</code>;
  if (Array.isArray(value)) return value.map(x => typeof x === 'object' ? JSON.stringify(x) : String(x)).join(', ');
  if (typeof value === 'object') return <code>{JSON.stringify(value)}</code>;
  const known = t.values[field];
  if (known && Object.hasOwn(known, String(value))) return field === 'result' ? <ResultState value={String(value)} labels={known} /> : label(known, String(value));
  return String(value);
}

// One list a stage left, whatever its name: a list this screen does not know is a table of its fields.
export function RecordTable({ name, rows }: { name: string; rows: RecordRow[] }) {
  if (rows.length === 0) return null;
  const fields = columns(name, rows);
  return <section data-record={name}>
    <h6>{label(t.records, name)}</h6>
    <Table head={fields.map(f => label(t.fields, f))} rows={rows.map(row => fields.map(f => typeof row[f] === 'number' ? row[f] as number : <Value key={f} field={f} value={row[f]} />))} />
  </section>;
}
