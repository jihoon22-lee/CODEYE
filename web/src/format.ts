import { ApiError } from './api';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';

// skipped: a scheduled run whose inputs equal its schedule's previous analysis; it is final, not completed.
export const TERMINAL_RUN = new Set(['completed', 'partial', 'failed', 'cancelled', 'skipped']);
const CANCELLABLE_RUN = new Set(['queued', 'preparing', 'running', 'finalizing']);

export const isKnownRunStatus = (status: string) => Object.hasOwn(t.runs.statusLabels, status);
export const isTerminalRun = (status: string) => TERMINAL_RUN.has(status);
export const canCancelRun = (status: string) => CANCELLABLE_RUN.has(status);

// An unrecognised status is shown as unknown and is never read as success or completion.
export function runStatusLabel(status: string): string {
  return isKnownRunStatus(status) ? t.runs.statusLabels[status]! : t.runs.statusUnknown;
}

export function shorten(value: string, max = 48): string {
  return value.length > max ? `${value.slice(0, max)}…` : value;
}

export type ErrorText = { message: string; detail: string | null; requestId: string | null };

export function describeError(error: unknown): ErrorText {
  if (!(error instanceof ApiError)) return { message: t.errors.unknown, detail: null, requestId: null };
  const requestId = error.requestId;
  if (error.kind === 'network') return { message: t.errors.network, detail: null, requestId };
  if (error.kind === 'invalid_response') return { message: t.errors.invalid_response, detail: null, requestId };
  const known = Object.hasOwn(t.errors.codes, error.code) ? t.errors.codes[error.code]
    : Object.hasOwn(t.pullRequest.errors, error.code) ? t.pullRequest.errors[error.code] : undefined;
  // The server's own wording is shown only for input validation, as plain text.
  // A folder that holds CODEYE's data: the server names the folders involved.
  const detail = error.code === 'VALIDATION_FAILED' || error.code === 'FOLDER_HOLDS_CODEYE_DATA' ? error.serverMessage : null;
  if (known) return { message: known, detail, requestId };
  const byStatus =
    error.status === 401 ? t.errors.unauthorized
    : error.status === 403 ? t.errors.forbidden
    : error.status === 404 ? t.errors.not_found
    : error.status === 409 ? t.errors.conflict
    : error.status === 400 || error.status === 422 ? t.errors.invalid
    : error.status >= 500 ? t.errors.server
    : t.errors.unknown;
  return { message: byStatus, detail, requestId };
}

const pad = (n: number) => String(n).padStart(2, '0');
// Local wall-clock text for "last confirmed" and stage times.
export function formatClock(d: Date): string {
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}
export function formatInstant(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${formatClock(d)}`;
}

export function formatReportInstant(iso: string): string {
  const time = new Date(iso);
  if (!Number.isFinite(time.getTime())) return iso;
  return time.toISOString().slice(0, 19).replace('T', ' ') + ' UTC';
}

// A past instant in words ("3분 전"); the exact time is shown next to it on hover.
export function formatRelative(iso: string, now: Date): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const r = t.relative;
  const seconds = Math.round((now.getTime() - d.getTime()) / 1000);
  // A minute of clock difference between server and browser still reads as now; later is shown as is.
  if (seconds < -60) return formatInstant(iso);
  if (seconds < 45) return r.now;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return r.minutes(minutes);
  const hours = Math.round(minutes / 60);
  if (hours < 24) return r.hours(hours);
  const days = Math.round(hours / 24);
  if (days < 7) return r.days(days);
  return formatInstant(iso).slice(0, 10);
}

// "icon label" for a run status; an unrecognised status keeps its raw value visible and is never read as success.
export function runStatusText(status: string): string {
  if (!isKnownRunStatus(status)) return `${t.runStatusUnknownIcon} ${t.runStatusRaw(t.runs.statusUnknown, shorten(status, 32))}`;
  return `${t.runStatusIcons[status] ?? t.runStatusUnknownIcon} ${t.runs.statusLabels[status]}`;
}

export const STAGE_ORDER = ['source', 'environment', 'documents', 'build', 'test', 'static_analysis', 'code_review', 'report'];
// The stages of a staged analysis have keys the earlier analysis never had, and names of their own.
export const isStagedProgress = (stages: { key: string }[]) => stages.some(s => s.key === 'checklist' || s.key === 'recheck' || s.key === 'summary');
export const stageNames = (staged: boolean): Record<string, string> => (staged ? analysisStagesKo.names : t.stages.names);
export const stageName = (key: string, staged = false): string =>
  Object.hasOwn(stageNames(staged), key) ? stageNames(staged)[key]! : t.stages.unknownName(shorten(key, 40));
export const stageStateText = (state: string): string =>
  Object.hasOwn(t.stages.states, state) ? t.stages.states[state]! : t.stages.unknownState(shorten(state, 40));
export function orderStages<T extends { key: string }>(stages: T[]): T[] {
  const rank = (k: string) => { const i = STAGE_ORDER.indexOf(k); return i < 0 ? STAGE_ORDER.length : i; };
  return stages.map((s, i) => ({ s, i })).sort((a, b) => rank(a.s.key) - rank(b.s.key) || a.i - b.i).map(x => x.s);
}
// The stages at work: the stages of a staged analysis run one after another, so it is the first of
// them; a later one that already shows work had a tool run ahead of it.
export const stagesAtWork = <T extends { key: string; state: string }>(stages: T[]): T[] => {
  const running = stages.filter(x => x.state === 'running');
  return isStagedProgress(stages) ? running.slice(0, 1) : running;
};
// The stages of a staged analysis that did not get done, in order. The record of an ended stage
// says so itself; without its word a stage none of whose tasks could run counts too, because the
// report has a place for each of the thirteen.
// The record alone decides once there is one: a tool that could not run leaves the tasks of a stage
// partly finished, not the stage.
export const undoneStages = <T extends { state: string; record_status: string | null }>(stages: T[]): T[] =>
  stages.filter(x => x.record_status !== null ? ['partial', 'not_done'].includes(x.record_status) : ['failed', 'partial', 'cancelled', 'skipped'].includes(x.state));
// Whether the tasks of a stage are partly finished while its record says how the stage itself went.
export const partlyByTools = (x: { state: string; record_status: string | null }): boolean => x.state === 'partial' && x.record_status !== null;
// The stages a screen lists: every stage of a staged analysis in the server's order, and for the
// earlier analysis the ones that have work.
export const shownStages = <T extends { key: string; state: string }>(stages: T[]): T[] =>
  isStagedProgress(stages) ? stages : orderStages(stages.filter(x => x.state !== 'no_tasks'));

// A project role in words; an unrecognised role keeps its raw value and grants nothing.
export const roleLabel = (role: string): string =>
  Object.hasOwn(t.accounts.roles, role) ? t.accounts.roles[role]! : t.accounts.roleUnknown(shorten(role, 32));

// cutLine is s on one line, cut to n characters.
export function cutLine(text: string | null, n = 100) {
  const one = (text ?? '').split(/\s+/).filter(Boolean).join(' ');
  const chars = Array.from(one);
  return chars.length <= n ? one : chars.slice(0, n).join('') + '…';
}

export function label(labels: Record<string, string>, key: string) {
  return Object.hasOwn(labels, key) ? labels[key] : key;
}
