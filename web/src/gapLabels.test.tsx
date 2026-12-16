// @ts-expect-error TS2591
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { gapGroups, gapVersions } from './reportGroups';
import { reportKo as t } from './locales/report-ko';

// (TC-1410) A raw gap code is never shown where a word belongs. The Go builder's own test
// (internal/report/gap_labels_test.go) checks that every code it can emit has a
// Go label; this one checks that the screen has a label for each of those.
describe('gap labels', () => {
  it('has a screen label for every gap code the Go labels name', () => {
    const go = readFileSync('../internal/report/messages_ko.go', 'utf8');
    const codes = [...go.matchAll(/"gap\.([a-z0-9_]+)":/g)].map((m) => m[1]!).filter((c) => !c.endsWith('_note'));
    expect(codes.length).toBeGreaterThan(40);
    const missing = codes.filter((c) => !Object.hasOwn(t.sections.gapLabels, c));
    expect(missing).toEqual([]);
  });

  it('reads the two TypeScript versions of a compiler-version gap into one sentence', () => {
    const gap = { section: 'static_analysis', code: 'compiler_version_differs', subject: 'tsc.m01 · TypeScript 5.9 · 6.0', detail: null };
    expect(gapVersions(gap)).toEqual(['5.9', '6.0']);
    expect(gapGroups([gap])[0]!.versions).toEqual(['5.9', '6.0']);
    expect(t.sections.gapLabels.compiler_version_differs).toBe('저장소와 다른 컴파일러 판');
    expect(t.sections.compilerVersionNote('5.9', '6.0')).toBe('저장소는 TypeScript 5.9, 검사는 6.0');
    expect(gapVersions({ ...gap, subject: 'tsc.m01' })).toBeNull();
  });

  it('keeps the Go versions of a toolchain gap apart and words them', () => {
    const base = { section: 'static_analysis', code: 'task_failed', detail: 'toolchain_unavailable' };
    const groups = gapGroups([
      { ...base, subject: 'go-vet.m01', toolchain: { required: '1.27.5', node: '1.27.4' } },
      { ...base, subject: 'go-vet.m02' },
    ]);
    expect(groups).toHaveLength(2);
    expect(groups[0]!.toolchain).toEqual({ required: '1.27.5', node: '1.27.4' });
    expect(t.sections.toolchainNote('1.27.5', '1.27.4')).toBe('모듈이 요구하는 Go는 1.27.5, 노드의 Go는 1.27.4입니다');
  });
});
