// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen } from '@testing-library/react';
import { backend, flush, renderApp } from './harness';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { parseRun } from './api';
import { PROJECT, SESSION, json, runView } from './test-utils';

// The run screen shows the operator's recovery confirmations of the run and the node's answer,
// exactly as GET /runs/{id} returned them: a member's view carries no node, an administrator's does.

const ADDRESS = '#/projects/p1/runs/run1';
const k = rp.operatorRecoveries;
const ATTEMPT = '0195f3a0-0000-7000-8000-000000000a01';
const NODE = '0195f3a0-0000-7000-8000-000000000b01';

beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 18, 12, 0, 0)); });
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState(null, '', '/');
});

const member = [
  { attempt_id: ATTEMPT, run_id: 'run1', confirmed_at: '2026-11-18T03:00:00Z', node_state: 'acknowledged', node_code: null, verification: 'identity_and_group', processes_alive: 0, answered_at: '2026-11-18T03:01:00Z' },
  { attempt_id: ATTEMPT.replace('a01', 'a02'), run_id: 'run1', confirmed_at: '2026-11-18T04:00:00Z', node_state: 'recovery_processes_alive', node_code: null, verification: null, processes_alive: 2, answered_at: '2026-11-18T04:01:00Z' },
  { attempt_id: ATTEMPT.replace('a01', 'a03'), run_id: 'run1', confirmed_at: '2026-11-18T05:00:00Z', node_state: 'unverifiable', node_code: 'journal_torn', verification: null, processes_alive: 0, answered_at: '2026-11-18T05:01:00Z' },
  { attempt_id: ATTEMPT.replace('a01', 'a04'), run_id: 'run1', confirmed_at: '2026-11-18T06:00:00Z', node_state: 'pending', node_code: null, verification: null, processes_alive: 0, answered_at: null },
];

async function open(recoveries: unknown[] | undefined, admin = false) {
  renderApp(backend({
    'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: admin }),
    'GET /api/v1/runs/run1': () => json(200, runView({ status: 'failed', version: 9, ...(recoveries === undefined ? {} : { operator_recoveries: recoveries }) })),
    'GET /api/v1/projects': () => json(200, { items: [PROJECT], next_cursor: null }),
  }), { hash: ADDRESS });
  await flush();
}

const part = () => screen.queryByRole('note', { name: k.title });

describe('operator recovery confirmations on the run screen', () => {
  it('shows each confirmation with the node answer and how it was verified, without a node for a member', async () => {
    await open(member);
    const el = part();
    expect(el).not.toBeNull();
    const items = [...el!.querySelectorAll('li')];
    expect(items.map(li => li.getAttribute('data-node-state'))).toEqual(['acknowledged', 'recovery_processes_alive', 'unverifiable', 'pending']);
    expect(items[0]!.textContent).toContain(k.states.acknowledged!);
    expect(items[0]!.textContent).toContain(k.verifications.identity_and_group!);
    expect(items[0]!.textContent).toContain(ATTEMPT);
    expect(items[1]!.textContent).toContain(k.processesAlive(2));
    expect(items[2]!.textContent).toContain(k.states.unverifiable!);
    expect(items[2]!.textContent).toContain(k.code('journal_torn'));
    expect(items[3]!.textContent).toContain(k.states.pending!);
    expect(items[3]!.textContent).not.toContain(k.answered('').trim());
    // The server sent no node: the screen names none.
    expect(el!.querySelector('[data-node]')).toBeNull();
    expect(el!.textContent).not.toContain('lease epoch');
    // The part is a notice in the run's own style, no new colour class.
    expect(el!.className).toBe('notice');
  });

  it("shows the node to an administrator only because the server sent it", async () => {
    await open([{ ...member[0], node_id: NODE, node_name: 'build-1', lease_epoch: 3 }, { ...member[3], node_id: NODE, node_name: null, lease_epoch: 1 }], true);
    const items = [...part()!.querySelectorAll('li')];
    expect(items[0]!.textContent).toContain(k.node('build-1'));
    expect(items[0]!.textContent).toContain(NODE);
    expect(items[0]!.textContent).toContain(k.leaseEpoch(3));
    expect(items[1]!.textContent).toContain(k.node(NODE));
  });

  it('says what it does not know instead of guessing', async () => {
    await open([{ ...member[0], node_state: 'something_new', verification: null }, { ...member[0], attempt_id: ATTEMPT.replace('a01', 'a05'), verification: 'new_check' }]);
    const items = [...part()!.querySelectorAll('li')];
    expect(items[0]!.textContent).toContain(k.stateUnknown('something_new'));
    expect(items[1]!.textContent).toContain(k.verificationUnknown('new_check'));
  });

  it('is absent when no operator confirmed a recovery of the run', async () => {
    await open(undefined);
    expect(screen.getByText('run1', { exact: false })).toBeTruthy();
    expect(part()).toBeNull();
  });

  it('keeps the node fields only when the server sent them', () => {
    const member0 = parseRun(runView({ operator_recoveries: [member[0]] })).operator_recoveries![0]!;
    expect('node_id' in member0 || 'node_name' in member0 || 'lease_epoch' in member0).toBe(false);
    const admin0 = parseRun(runView({ operator_recoveries: [{ ...member[0], node_id: NODE, node_name: null, lease_epoch: 2 }] })).operator_recoveries![0]!;
    expect(admin0).toMatchObject({ node_id: NODE, node_name: null, lease_epoch: 2 });
  });
});
