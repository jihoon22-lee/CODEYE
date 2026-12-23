// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import { AUDIT_ACTIONS } from './accounts';
import { createApi, type CertificateStatus, type OperatorRecovery } from './api';
import { ko } from './locales/ko';
import { runProgressKo } from './locales/run-progress-ko';
import { PullRequestPanel } from './PullRequestPanel';
import type { InlineComments, RunPullRequest } from './pullRequest';
import { OperatorRecoveries } from './RunPanel';
import { ServiceHealth } from './ServiceHealth';
import { apiEnum, mockFetch, serverCodes } from './test-utils';

afterEach(cleanup);

// How a request to GitHub can fail.
const failures = serverCodes('github/client.go', 'Kind');
// Why the permission check says the platform credential may not comment on a pull request. A reason
// added to the check counts until it is named here as one that never refuses a comment.
const neverRefusesComment = ['read_request_succeeded', 'classic_scope', 'token_permissions_not_exposed', 'issues_disabled', 'repository_empty', 'repository_not_given', 'account_unknown'];
const refusals = serverCodes('github/permissions.go', 'Reason').filter(code => !neverRefusesComment.includes(code));

// The reasons that only the result comment can have; the others of the poster stop line comments too.
const onlyResultComment = ['newer_run_posted', 'report_missing', 'report_invalid', 'github_token_missing'];

const pullRequest = (reason: string | null, inline: InlineComments | null): RunPullRequest => ({
  number: 7, url: 'https://github.com/acme/widget/pull/7', repository: 'github.com/acme/widget', title: 't',
  base_ref: 'main', base_sha: 'a'.repeat(40), head_ref: 'topic', head_sha: 'b'.repeat(40), head_repository: 'acme/widget', changed_files: 1,
  comment: { requested: true, state: 'failed', attempts: 6, next_attempt_at: null, reason, url: null, inline },
});
const inlineFailed = (reason: string): InlineComments => ({ state: 'failed', limit: 10, posted: 0, already_posted: 0, outside_changes: 0, over_limit: 0, not_posted: 1, reason, review_url: null });

// The text in parentheses that the line shows as its reason.
function shownReason(pr: RunPullRequest, line: (container: HTMLElement) => Element): string {
  const { container, unmount } = render(<PullRequestPanel api={createApi({ fetch: mockFetch(() => 'network').fetch })} runId="run1" pr={pr} hasReport={false} />);
  const text = /\((.*)\)/.exec(line(container).textContent ?? '')?.[1] ?? '';
  unmount();
  return text;
}
const expectWords = (codes: string[], shown: (code: string) => string) => {
  expect(codes.filter(code => { const text = shown(code); return !/[가-힣]/.test(text) || text.includes(code); })).toEqual([]);
};

// TC-1888: the pull request line of a run and the audit log show words for every code of the server.
describe('the words of the pull request comment line', () => {
  it('gives the reason of the result comment in words', () => {
    const codes = [...serverCodes('prcomment/poster.go', 'Reason'), ...failures];
    expect(codes.length).toBeGreaterThanOrEqual(12);
    expectWords(codes, code => shownReason(pullRequest(code, null), c => c.querySelector('p.small')!));
  });

  it('gives the reason of the line comments in words', () => {
    const codes = [...serverCodes('prcomment/inline.go', 'InlineReason'), ...serverCodes('prcomment/poster.go', 'Reason').filter(code => !onlyResultComment.includes(code)), ...failures, ...refusals];
    expect(codes.length).toBeGreaterThanOrEqual(19);
    expectWords(codes, code => shownReason(pullRequest(null, inlineFailed(code)), c => c.querySelector('[data-inline-state]')!));
  });
});

describe('the words of the audit log', () => {
  const actions = serverCodes('storage/postgres/audit.go', 'Audit');

  it('names every action and offers it as a filter', () => {
    expect(actions.length).toBeGreaterThanOrEqual(54);
    expect(actions.filter(action => !Object.hasOwn(ko.accounts.audit.actions, action))).toEqual([]);
    expect(actions.filter(action => !(AUDIT_ACTIONS as readonly string[]).includes(action))).toEqual([]);
  });

  it('names every target type', () => {
    const types = apiEnum('target_type: {');
    expect(types.length).toBeGreaterThanOrEqual(16);
    expect(types.filter(type => !Object.hasOwn(ko.accounts.audit.targetTypes, type))).toEqual([]);
  });
});

// TC-1889: the other codes the screens receive.
describe('the words of the service health and the operator recoveries', () => {
  it('says why the certificate file cannot be read', () => {
    const reasons = apiEnum('position: {type: integer, minimum: 1, description: 파일 안에서');
    expect(reasons).toContain('no_certificate');
    expectWords(reasons, reason => {
      const tls: CertificateStatus = { path: '/srv/tls.pem', state: 'unreadable', not_after: null, days_remaining: null, reason };
      const { container, unmount } = render(<ServiceHealth tls={tls} recovery={null} />);
      const text = /\((.*)\)/.exec(container.querySelector('[data-cert]')!.textContent ?? '')?.[1] ?? '';
      unmount();
      return text;
    });
  });

  // The states share the prefix of the codes; they are what a code explains.
  const states = [...Object.keys(runProgressKo.operatorRecoveries.states), 'recovery_processes_alive'];
  const recovery = (node_code: string | null, verification: string | null): OperatorRecovery => ({
    attempt_id: 'a1', confirmed_at: '2026-11-18T03:00:00Z', node_state: verification === null ? 'rejected' : 'acknowledged',
    node_code, verification, processes_alive: 0, answered_at: null,
  });
  const shown = (item: OperatorRecovery, part: string) => {
    const { container, unmount } = render(<OperatorRecoveries items={[item]} />);
    const text = container.querySelector(part)?.textContent ?? '';
    unmount();
    return text;
  };

  it('says why a node did not close an attempt', () => {
    const codes = serverCodes('nodeproto/nodeproto.go', 'Recovery').filter(code => !states.includes(code));
    expect(codes.length).toBeGreaterThanOrEqual(13);
    expectWords(codes, code => shown(recovery(code, null), 'li p span'));
  });

  it('says how a node checked an attempt', () => {
    const codes = serverCodes('nodeproto/nodeproto.go', 'Verified');
    expect(codes.length).toBeGreaterThanOrEqual(4);
    expectWords(codes, code => shown(recovery(null, code), 'li p + p'));
  });
});
