// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { DoctorView } from './DoctorView';
import example from '../../examples/doctor.json';
import { ko as t } from './locales/ko';
import { inView } from './test-utils';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
function upload(text: () => Promise<string>) {
  fireEvent.change(screen.getByLabelText('진단 JSON 파일 열기'), { target: { files: [{ size: 100, text }] } });
}
it('reads diagnostics locally and clears stale results when the next file is invalid', async () => {
  const fetch = vi.fn(); vi.stubGlobal('fetch', fetch);
  render(<DoctorView />);
  upload(async () => JSON.stringify(example));
  expect(await screen.findByRole('table')).toBeTruthy();
  expect(screen.getByText('미설정')).toBeTruthy();
  upload(async () => '{}');
  expect(await screen.findByRole('alert')).toBeTruthy();
  expect(screen.queryByRole('table')).toBeNull();
  expect(fetch).not.toHaveBeenCalled();
});
it('keeps the newest import when an older file finishes later', async () => {
  render(<DoctorView />);
  let finish!: (text: string) => void;
  upload(() => new Promise(resolve => { finish = resolve; }));
  upload(async () => '{}');
  await screen.findByRole('alert');
  await act(async () => finish(JSON.stringify(example)));
  expect(screen.queryByRole('table')).toBeNull();
  expect(screen.getByRole('alert')).toBeTruthy();
});

// TC-1880: a failed check that matters is told apart from a tool that is only missing: the ones that
// matter come first, marked, and their number is said before the table.
const failing = (ids: string[]) => ({ ...example,
  checks: example.checks.map(c => ids.includes(c.id) ? { id: c.id, status: 'unavailable', reason: c.id === 'analyzers' ? 'no_baseline_analyzer' : 'connection_failed', blocking: true } : c) });
const rows = () => screen.getAllByRole('row').slice(1);
const idOf = (row: HTMLElement) => row.querySelector('th')!.textContent;
it('shows the checks that must be fixed first, marked, before the others', async () => {
  render(<DoctorView />);
  upload(async () => JSON.stringify(failing(['analyzers', 'database'])));
  await screen.findByRole('table');
  expect(rows().map(idOf)).toEqual(['analyzers', 'database', ...example.checks.map(c => c.id).filter(id => id !== 'analyzers' && id !== 'database')]);
  expect(rows().filter(r => r.textContent!.includes(t.fixFirst)).map(idOf)).toEqual(['analyzers', 'database']);
  expect(screen.getByText(t.fixFirstCount(2))).toBeTruthy();
  // A tool that is only missing has the same status and no mark.
  const rust = rows().find(r => idOf(r) === 'rust')!;
  expect(rust.textContent).toContain(t.statuses.unavailable);
  expect(rust.querySelector('.badge')).toBeNull();
});
it('marks nothing when no check that matters failed', async () => {
  render(<DoctorView />);
  upload(async () => JSON.stringify(example));
  await screen.findByRole('table');
  expect(rows().map(idOf)).toEqual(example.checks.map(c => c.id));
  expect(document.body.textContent).not.toContain(t.fixFirst);
});

// TC-1075: what the diagnostic is lives in the guide behind the help link; what the file view can and
// cannot show (read only here, the checks the file recorded) stays in view.
it('links the guide for what the diagnostic is and keeps the limits of the file view in view', () => {
  render(<DoctorView />);
  expect(screen.getByRole('link', { name: t.help.label }).getAttribute('href')).toBe(t.help.doctor);
  expect(document.querySelector('.page-head p')).toBeNull();
  for (const text of [t.limitation, t.privacy, t.commandHelp]) expect(inView(screen.getByText(text))).toBe(true);
});
