// @vitest-environment jsdom
// The project has no Node type definitions; the stylesheet is read as text because vitest blanks CSS imports.
// @ts-expect-error TS2591
import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import example from '../../examples/comparison.json';
import { createApi } from './api';
import { parseAnalysisReport } from './analysisReport';
import { parseComparison } from './comparison';
import { ReportDocument } from './ReportPanel';
import type { ComparisonLoad } from './HistoryView';
import { mockFetch, json } from './test-utils';

// The order of events behind a linked finding on a phone: the report is drawn and the page lands on
// the finding, then the comparison arrives and adds badges above it. jsdom has no layout, so these
// tests follow what the page is asked to scroll to and when, not where it ends up.

const copy = structuredClone(sectioned) as Record<string, any>;
copy.demo = false;
const report = parseAnalysisReport(copy, copy.run_id);
const [first, second] = report.findings.filter(f => f.producer === 'tool');
const api = createApi({ fetch: mockFetch(() => json(500, {})).fetch });
const reload = vi.fn();
const href = (id: string) => '#/findings/' + id;
const loading: ComparisonLoad = { state: 'loading' };
const failed: ComparisonLoad = { state: 'failed', error: { message: 'x' } as never };
const ready: ComparisonLoad = { state: 'ready', value: parseComparison(example, example.run_id) };

let scrolled: Element[];
let original: typeof Element.prototype.scrollIntoView | undefined;

beforeEach(() => {
  scrolled = [];
  original = Element.prototype.scrollIntoView;
  Element.prototype.scrollIntoView = function (this: Element) { scrolled.push(this); };
});
afterEach(() => {
  cleanup();
  if (original) Element.prototype.scrollIntoView = original;
  else Reflect.deleteProperty(Element.prototype, 'scrollIntoView');
});

const document_ = (load: ComparisonLoad, focus: string) =>
  <ReportDocument report={report} history={{ load, api, reload }} links={{ focus, href }} />;
const landings = (id: string) => scrolled.filter(el => el.tagName === 'SUMMARY' && el.closest('details')?.dataset.findingId === id).length;

describe('landing on a linked finding', () => {
  it('lands without waiting for the comparison and again once it is read', () => {
    const view = render(document_(loading, first!.id));
    expect(landings(first!.id)).toBe(1);
    view.rerender(document_(ready, first!.id));
    expect(landings(first!.id)).toBe(2);
    view.rerender(document_({ ...ready }, first!.id));
    expect(landings(first!.id)).toBe(2);
  });

  it('does not land again, or wait, when the comparison cannot be read', () => {
    const view = render(document_(loading, first!.id));
    view.rerender(document_(failed, first!.id));
    expect(landings(first!.id)).toBe(1);
  });

  it.each(['wheel', 'touchmove', 'keydown', 'pointerdown'])('leaves a reader who used %s where they are', (type) => {
    const view = render(document_(loading, first!.id));
    expect(landings(first!.id)).toBe(1);
    act(() => { fireEvent(window, new Event(type)); });
    view.rerender(document_(ready, first!.id));
    expect(landings(first!.id)).toBe(1);
  });

  it('lands on a different finding the address names next, even after the reader moved', () => {
    const view = render(document_(loading, first!.id));
    act(() => { fireEvent(window, new Event('wheel')); });
    view.rerender(document_(loading, second!.id));
    expect(landings(second!.id)).toBe(1);
    // The reader's earlier movement belongs to the old address; the new one is landed on again
    // once the comparison is read, unless the reader moves after landing on it.
    act(() => { fireEvent(window, new Event('touchmove')); });
    view.rerender(document_(ready, second!.id));
    expect(landings(second!.id)).toBe(1);
  });

  it('lands again after a new address for a reader who moved only before it', () => {
    const view = render(document_(loading, first!.id));
    act(() => { fireEvent(window, new Event('wheel')); });
    view.rerender(document_(loading, second!.id));
    view.rerender(document_(ready, second!.id));
    expect(landings(second!.id)).toBe(2);
  });

  it('stops listening to the reader when the report goes away', () => {
    const added = vi.spyOn(window, 'addEventListener');
    const removed = vi.spyOn(window, 'removeEventListener');
    render(document_(loading, first!.id)).unmount();
    const types = (spy: typeof added) => spy.mock.calls.map(c => c[0]).filter(t => ['wheel', 'touchmove', 'keydown', 'pointerdown'].includes(String(t))).sort();
    expect(types(removed)).toEqual(types(added));
    expect(types(added)).toHaveLength(4);
    added.mockRestore();
    removed.mockRestore();
  });
});

describe('the sticky tab bar the landing clears', () => {
  const heights: number[] = [];
  // Every element that is watched for its size; the tab strip in the bar watches its own.
  const observers = new Set<() => void>();
  const rect = Element.prototype.getBoundingClientRect;
  const observer = globalThis.ResizeObserver;

  beforeEach(() => {
    heights.length = 0;
    observers.clear();
    Element.prototype.getBoundingClientRect = function (this: Element) {
      return this.classList.contains('report-rail') ? { height: heights.at(-1) ?? 0 } as DOMRect : rect.call(this);
    };
    globalThis.ResizeObserver = class { constructor(private readonly cb: () => void) { observers.add(cb); } observe() {} unobserve() {} disconnect() { observers.delete(this.cb); } } as never;
  });
  afterEach(() => {
    Element.prototype.getBoundingClientRect = rect;
    globalThis.ResizeObserver = observer;
  });

  const token = (container: HTMLElement) => container.querySelector<HTMLElement>('.web-report')!.style.getPropertyValue('--report-rail-height');

  it('is measured before the page lands and followed while it changes', () => {
    heights.push(58);
    const view = render(document_(loading, first!.id));
    expect(token(view.container)).toBe('58px');
    heights.push(104);
    act(() => observers.forEach(size => size()));
    expect(token(view.container)).toBe('104px');
  });

  it('keeps the stylesheet default while the bar has no height', () => {
    heights.push(0);
    const view = render(document_(loading, first!.id));
    expect(token(view.container)).toBe('');
  });
});

describe('the scroll margins of the landing targets', () => {
  const css: string = readFileSync('src/report.css', 'utf8');
  const narrow = css.slice(css.indexOf('@container codeye-report (width < 52rem)'), css.indexOf('@container codeye-report (max-width: 32rem)'));

  it('start where the sticky bar ends, from the token the bar is placed by', () => {
    expect(narrow).toMatch(/\.report-rail \{[^}]*position: sticky;[^}]*top: var\(--report-rail-top\);/);
    const rule = narrow.match(/\.web-report :is\(([^{]*)\) \{ scroll-margin-block-start: var\(--report-landing-margin\); \}/);
    expect(rule).not.toBeNull();
    for (const target of ['.report-tab-content', '.report-section', '.finding-card summary', '.report-workbench-detail', '.report-workbench-detail .report-finding-heading']) {
      expect(rule![1]).toContain(target);
    }
    expect(css).toMatch(/--report-landing-margin: calc\(var\(--report-rail-top\) \+ var\(--report-rail-height\) \+ [.\d]+rem\);/);
    expect(narrow).not.toMatch(/scroll-margin[^;]*\b4rem/);
  });
});
