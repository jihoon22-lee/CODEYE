// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { Skeleton } from './LoadState';

afterEach(cleanup);

describe('loading skeleton', () => {
  it('mounts its live region empty and then says what is loading, so the sentence is announced', () => {
    // The first output, before effects run, is what the page receives on insertion.
    const first = document.createElement('div');
    first.innerHTML = renderToStaticMarkup(<Skeleton label="불러오는 중…" />);
    expect(first.querySelector('[role="status"]')!.textContent).toBe('');
    render(<Skeleton label="불러오는 중…" />);
    expect(screen.getByRole('status').textContent).toBe('불러오는 중…');
  });

  it('carries the sentence from the start when it sits in a caller\'s live region', () => {
    const first = document.createElement('div');
    first.innerHTML = renderToStaticMarkup(<Skeleton label="불러오는 중…" live={false} />);
    expect(first.querySelector('[role="status"]')).toBeNull();
    expect(first.textContent).toBe('불러오는 중…');
  });
});
