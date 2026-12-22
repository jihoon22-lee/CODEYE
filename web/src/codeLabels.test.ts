import { describe, expect, it } from 'vitest';
import goSource from '../../internal/report/code_labels.go?raw';
import { codeLabels, codeText, unitText } from './locales/codeLabels';
import { ko } from './locales/ko';
import { reportKo } from './locales/report-ko';
import { findingActionsKo } from './locales/finding-actions-ko';
import { explainReason } from './ReportParts';
import { reasonText } from './StageView';
import runProgress from '../../examples/run-progress.json';
import projectActivity from '../../examples/project-activity.json';

// The stored example reports and observation documents, written by real worker runs.
const examples = import.meta.glob('../../examples/{report*,observations-*}.json', { eager: true, import: 'default' }) as Record<string, unknown>;

// One catalog serves the Go renderers and this screen: the web maps are that
// catalog and not copies, and the Go side embeds the same file.
describe('shared code catalog', () => {
  it('is the table every web surface reads', () => {
    expect(reportKo.reasons).toBe(codeLabels.reasons);
    expect(ko.stages.reasonLabels).toBe(codeLabels.reasons);
    expect(reportKo.sections.modelReasons).toBe(codeLabels.model_reasons);
  });

  // The Go renderers read disposition.<value> from the same catalog
  // (internal/report TestDispositionNamesComeFromTheSharedCatalog).
  it('names each disposition once, on every screen', () => {
    expect(ko.history.dispositions).toBe(codeLabels.dispositions);
    expect(Object.keys(codeLabels.dispositions).sort()).toEqual(['accepted_risk', 'acknowledged', 'false_positive', 'fixed_by_user', 'open', 'suppressed']);
    for (const [value, name] of Object.entries(findingActionsKo.choices)) {
      if (value !== 'open') expect(name).toBe(codeLabels.dispositions[value]);
    }
  });

  it('is the file the Go renderers embed', () => {
    expect(goSource).toContain('//go:embed reportui/code_labels_ko.json');
  });

  it('words a code on the report and on the run page', () => {
    for (const code of ['mypy_failed', 'cppcheck_failed', 'tsconfig_invalid', 'node_modules_outside_snapshot', 'java_compilation_failed', 'spotbugs_failed']) {
      expect(explainReason(code)).not.toBe(code);
      expect(reasonText(code)).not.toContain(code);
    }
  });

  it('words a code with a detail and a composed upstream code, and leaves an unknown code as it is', () => {
    expect(reasonText('source_bytes_limit_exceeded')).toContain('전체 크기');
    expect(reasonText('source_entries_limit_exceeded')).toContain('파일·폴더 수');
    expect(codeText('static_analysis_gap:go')).toMatch(/ \(go\)$/);
    expect(codeText('upstream_interpret_skipped')).toContain('interpret');
    expect(codeText('upstream_interpret_exploded')).toBeNull();
    expect(explainReason('code_nobody_defined')).toBe('code_nobody_defined');
    expect(unitText('no_such_counter')).toBe('no_such_counter');
    expect(unitText('analyzed_clean')).not.toBe('analyzed_clean');
    // A counter with only a reason text reads as that text.
    expect(unitText('imports_unresolved')).toBe(codeLabels.reasons.imports_unresolved);
  });

  // The same texts as the Go renderers (TestADetailThatIsACodeReadsAsItsWords). TC-1833
  it('words a detail that is a code of the catalog, and shows any other detail as it is', () => {
    const r = codeLabels.reasons;
    expect(codeText('stage_held_without_pictures:model_request_refused')).toBe(`${r.stage_held_without_pictures}. 이유: ${r.model_request_refused}`);
    expect(codeText('stage_held_without_pictures:static_analysis_gap:go')).toBe(`${r.stage_held_without_pictures}. 이유: ${r.static_analysis_gap} (go)`);
    expect(codeText('stage_held_without_pictures:code_nobody_defined')).toBe(`${r.stage_held_without_pictures} (code_nobody_defined)`);
    expect(codeText('static_analysis_gap:go')).toBe(`${r.static_analysis_gap} (go)`);
  });

  it('keeps unit and reason spaces apart where one word means two things', () => {
    expect(unitText('dependency_unavailable')).not.toBe(codeText('dependency_unavailable'));
    for (const code of Object.keys(codeLabels.model_reasons)) expect(codeLabels.reasons).not.toHaveProperty(code);
  });
});

// Every reason, limitation and counter in the stored example reports and
// observation documents (written by real worker runs) reads as words.
describe('stored example codes', () => {
  const seen: { code: string; unit: boolean; file: string }[] = [];
  const walk = (value: unknown, file: string) => {
    if (Array.isArray(value)) return value.forEach(v => walk(v, file));
    if (value === null || typeof value !== 'object') return;
    for (const [key, v] of Object.entries(value)) {
      if ((key === 'packages' || key === 'units') && v && typeof v === 'object' && !Array.isArray(v)) {
        for (const unit of Object.keys(v)) seen.push({ code: unit, unit: true, file });
      } else if (key === 'limitations' && Array.isArray(v)) {
        for (const c of v) if (typeof c === 'string' && /^[a-z][a-z0-9]*(_[a-z0-9]+)+(:|$)/.test(c)) seen.push({ code: c.split(':')[0], unit: false, file });
      } else if ((key === 'reason' || key === 'task_reason') && typeof v === 'string' && /^[a-z][a-z0-9]*(_[a-z0-9]+)+(:|$)/.test(v)) {
        seen.push({ code: v.split(':')[0], unit: false, file });
      } else walk(v, file);
    }
  };
  for (const [file, document] of Object.entries(examples)) walk(document, file);
  it('has words for every code', () => {
    expect(seen.length).toBeGreaterThan(100);
    const missing = seen.filter(c => c.unit ? unitText(c.code) === c.code : codeText(c.code) === null);
    expect(missing.map(c => `${c.code} in ${c.file}`)).toEqual([]);
  });
});

// The hint of where to act is web-only: the screens show it after the catalog
// text, and the catalog the Go exports read never carries it.
describe('web-only reason hints', () => {
  it('follow the catalog text on the report and the run page', () => {
    const text = codeLabels.reasons.tool_not_configured;
    expect(explainReason('tool_not_configured')).toBe(`${text} — 도구 메뉴에서 설치 방법을 확인하세요`);
    expect(reasonText('tool_not_configured')).toContain('도구 메뉴에서 설치 방법을 확인하세요');
    expect(explainReason('mypy_failed')).toBe(codeLabels.reasons.mypy_failed);
  });

  it('are not in the shared catalog', () => {
    for (const code of Object.keys(ko.stages.reasonHints)) {
      const text = codeLabels.reasons[code] ?? codeLabels.model_reasons[code];
      expect(text).toBeTruthy();
      expect(text).not.toContain(ko.stages.reasonHints[code]);
    }
    for (const text of [...Object.values(codeLabels.reasons), ...Object.values(codeLabels.model_reasons)]) expect(text).not.toContain('메뉴');
  });
});

// Every reason the server declares for a task, a stage or a queued run reads as words on the
// run page: the completion and task reasons of the node protocol, the stage reasons of the
// domain, and the waiting reasons of a queued run. The Go test TestEmittedCodesHaveLabels
// scans the worker packages too; this one reads the declarations the run page shows most.
const serverSources = import.meta.glob(['../../internal/nodeproto/*.go', '../../internal/domain/*.go', '!**/*_test.go'],
  { eager: true, query: '?raw', import: 'default' }) as Record<string, string>;

describe('server reason codes', () => {
  const declared = (prefix: string) => {
    const codes = new Set<string>();
    for (const source of Object.values(serverSources)) {
      for (const m of source.matchAll(new RegExp(`\\b${prefix}\\w*\\s*(?:string\\s*)?=\\s*"([a-z][a-z0-9_]*)"`, 'g'))) codes.add(m[1]!);
    }
    return [...codes].sort();
  };

  it('has words for every task and stage reason', () => {
    const reasons = declared('Reason');
    expect(reasons.length).toBeGreaterThan(30);
    expect(reasons.filter(code => reasonText(code).includes(code))).toEqual([]);
  });

  it('has words for every waiting reason of a queued run', () => {
    const waiting = declared('Waiting');
    expect(waiting.length).toBeGreaterThan(5);
    expect(waiting.filter(code => !Object.hasOwn(ko.runs.waitingLabels, code))).toEqual([]);
  });

  it('has words for the stage reasons in the API examples of a run and a project list row', () => {
    const reasons = [runProgress, projectActivity].flatMap(doc => (doc as { progress?: { stages: { reasons: string[] }[] }; stages?: { reasons: string[] }[] }))
      .flatMap(doc => (doc.progress?.stages ?? doc.stages ?? []).flatMap(s => s.reasons));
    expect(reasons.length).toBeGreaterThan(0);
    expect(reasons.filter(code => reasonText(code).includes(code))).toEqual([]);
  });

  it('reads a reason this screen does not know as an unknown reason, not as a bare code', () => {
    expect(reasonText('tool_failed')).toBe(ko.stages.reasonLabel(ko.stages.unknownReason('tool_failed')));
    expect(reasonText('tool_failed')).not.toBe('사유: tool_failed');
  });
});
