import { createContext, useContext, type ReactNode } from 'react';
import type { AnalysisReport, Finding } from '../analysisReport';
import type { Api } from '../api';
import type { FindingStatus } from '../comparison';
import { label } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import type { AnalysisCommand, AssessmentCase, ChecklistItem, DocPromise, ProblemPlace, ResultItem, StageID, StagedAnalysis } from './model';

// What the parts of one staged report share: its data by ID, how to read a saved file and how to
// move to another part of the screen.
export type AnalysisView = {
  report: AnalysisReport;
  analysis: StagedAnalysis;
  api?: Api;
  findings: Map<string, Finding>;
  commands: Map<string, AnalysisCommand>;
  cases: ReadonlyMap<string, AssessmentCase>;
  counterparts: ReadonlyMap<string, string>;
  backToSummary?: (findingID: string) => void;
  checklist: ReadonlyMap<string, ChecklistItem>;
  promises: ReadonlyMap<string, DocPromise>;
  promiseByFinding: ReadonlyMap<string, DocPromise>;
  statuses: ReadonlyMap<string, FindingStatus>;
  placeOf: (findingID: string) => ProblemPlace | null;
  openFinding: (findingID: string, from?: 'lead') => void;
  openItem: (item: ResultItem) => void;
  openStage: (stage: StageID) => void;
  openChecklist: (id: string) => void;
  // Whether the report of another analysis is gone, by its run: each is asked for once.
  goneReports: Map<string, Promise<boolean>>;
};
const AnalysisContext = createContext<AnalysisView | null>(null);
export const AnalysisProvider = AnalysisContext.Provider;
export function useAnalysis(): AnalysisView {
  const view = useContext(AnalysisContext);
  if (!view) throw new Error('no staged report');
  return view;
}

export const stageTitle = (id: string) => label(t.stages, id);

// A state in words with its sign; the colour only repeats it. An unknown state is never coloured.
export type Tone = 'ok' | 'warn' | 'bad' | 'info' | 'muted' | 'plain';
export function State({ tone, icon, children, ...data }: { tone: Tone; icon?: string; children: ReactNode } & { [key: `data-${string}`]: string | undefined }) {
  return <span className="an-state" data-tone={tone} {...data}>{icon && <span aria-hidden="true">{icon} </span>}{children}</span>;
}
const STAGE_TONES: Record<string, Tone> = { done: 'ok', partial: 'warn', not_done: 'bad', not_applicable: 'muted' };
export const stageTone = (status: string): Tone => STAGE_TONES[status] ?? 'plain';
export function StageState({ status }: { status: string }) {
  return <State tone={stageTone(status)} icon={t.stageIcon[status]} data-stage-status={status}>{label(t.stageStatus, status)}</State>;
}
const RESULT_TONES: Record<string, Tone> = {
  pass: 'ok', works: 'ok', clear: 'ok', met: 'ok', ran: 'ok', read: 'ok', correct: 'ok', consistent: 'ok', recovered: 'ok', skip: 'muted', skipped: 'muted', not_needed: 'muted',
  fail: 'bad', broken: 'bad', problem: 'bad', different: 'bad', missing: 'bad', failed: 'bad', conflict: 'bad', data_lost: 'bad', did_not_restart: 'bad', could_not_run: 'bad',
  partial: 'warn', no_test: 'warn', fix: 'warn', not_tried: 'muted', unchecked: 'muted',
};
const ICONS: Record<Tone, string> = { ok: '✓', warn: '△', bad: '✕', info: '', muted: '–', plain: '' };
export function ResultState({ value, labels }: { value: string; labels: Record<string, string> }) {
  const tone = Object.hasOwn(labels, value) ? RESULT_TONES[value] ?? 'plain' : 'plain';
  return <State tone={tone} icon={ICONS[tone]} data-result={value}>{label(labels, value)}</State>;
}
