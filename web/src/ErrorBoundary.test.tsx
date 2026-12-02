// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ErrorBoundary } from './ErrorBoundary';
import { ko as t } from './locales/ko';

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

function Broken({ when }: { when: boolean }): string {
  if (when) throw new Error('render failed');
  return 'drawn';
}

describe('error boundary', () => {
  it('keeps a failed screen from blanking the page and says what to do', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    render(<ErrorBoundary resetKey="a"><Broken when /></ErrorBoundary>);
    const alert = screen.getByRole('alert');
    expect(alert.textContent).toContain(t.errorBoundary.title);
    expect(alert.textContent).toContain(t.errorBoundary.body);
    // The error text of the exception is not shown: it may hold data from the server.
    expect(alert.textContent).not.toContain('render failed');
    expect(screen.getByRole('button', { name: t.errorBoundary.reload })).toBeTruthy();
  });

  it('draws the screen again when the screen changes', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const view = render(<ErrorBoundary resetKey="a"><Broken when /></ErrorBoundary>);
    expect(screen.getByRole('alert')).toBeTruthy();
    view.rerender(<ErrorBoundary resetKey="b"><Broken when={false} /></ErrorBoundary>);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText('drawn')).toBeTruthy();
  });

  it('reloads the page from the button', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const reload = vi.fn();
    render(<ErrorBoundary resetKey="a" reload={reload}><Broken when /></ErrorBoundary>);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: t.errorBoundary.reload })); });
    expect(reload).toHaveBeenCalledOnce();
  });

  it('shows its children when nothing fails', () => {
    render(<ErrorBoundary resetKey="a"><Broken when={false} /></ErrorBoundary>);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText('drawn')).toBeTruthy();
  });
});
