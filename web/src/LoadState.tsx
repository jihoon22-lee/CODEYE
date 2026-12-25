import { useEffect, useState, type ReactNode } from 'react';
import type { ErrorText } from './format';
import { ko as t } from './locales/ko';

export function ErrorNote({ error }: { error: ErrorText }) {
  return <p role="alert" className="error">{error.message}{error.detail ? <> {error.detail}</> : null}{error.requestId ? <small> {t.errors.requestId(error.requestId)}</small> : null}</p>;
}

// What a screen shows before its data arrives and when reading it failed. The skeleton takes the
// rough shape of what is coming (list rows, a table, a block of text) and carries the loading
// sentence as its text alternative; the bars themselves are decoration and hidden from assistive
// technology. live=false when the caller already sits in a live region. A live region inserted
// with its text already in it is not announced by every screen reader, so the region mounts empty
// and the sentence follows once it is in the page.
export type SkeletonShape = 'rows' | 'table' | 'block' | 'line';

export function Skeleton({ label, shape = 'rows', count, live = true }: { label: string; shape?: SkeletonShape; count?: number; live?: boolean }) {
  const n = count ?? (shape === 'line' ? 1 : shape === 'block' ? 3 : 4);
  const [mounted, setMounted] = useState(!live);
  useEffect(() => setMounted(true), []);
  return <div className="skeleton" data-shape={shape} role={live ? 'status' : undefined}>
    <span className="visually-hidden">{mounted ? label : ''}</span>
    <div aria-hidden="true">
      {Array.from({ length: n }, (_, i) => <div key={i} className="sk-row"><span className="sk-bar sk-main" />{shape !== 'line' && <span className="sk-bar sk-sub" />}</div>)}
    </div>
  </div>;
}

// A list or screen that could not be read: the cause (with the request ID when the server gave
// one), what the user can do now (read again), and anything the caller adds (the last good read).
export function LoadError({ error, prefix, onRetry, retryLabel, children }: { error: ErrorText; prefix?: string; onRetry: () => void; retryLabel: string; children?: ReactNode }) {
  return <div className="load-error">
    <ErrorNote error={prefix ? { ...error, message: `${prefix} ${error.message}` } : error} />
    {children}
    <div className="actions"><button type="button" onClick={onRetry}>{retryLabel}</button></div>
  </div>;
}
