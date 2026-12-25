import { useId, useRef, useState, type FormEvent } from 'react';
import { ApiError } from './api';
import { describeError, type ErrorText } from './format';
import { ko as t } from './locales/ko';
import { ErrorNote } from './LoadState';
import type { SessionController, SessionUser } from './session';
import { useWait } from './wait';

type Props = { controller: SessionController; user: SessionUser; forced: boolean; onDone?: () => void };
type Problem = { kind: 'local'; text: string } | { kind: 'server'; error: ErrorText };

// Sets or changes the signed-in user's password. Forced when the session has must_change_password:
// then this is the only screen. Passwords stay in the input elements and are cleared on every submit.
export function PasswordForm({ controller, user, forced, onDone }: Props) {
  const current = useRef<HTMLInputElement>(null);
  const next = useRef<HTMLInputElement>(null);
  const confirm = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState<Problem | null>(null);
  const [done, setDone] = useState(false);
  // Set when this screen gave a login-link-only account its email: the password form that follows says so.
  const [emailSet, setEmailSet] = useState(false);
  const { remaining, wait } = useWait();
  const uid = useId();
  const s = t.accounts.password;
  const needsCurrent = user.hasPassword;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending || remaining > 0) return;
    const values = [current, next, confirm].map(r => r.current?.value ?? '');
    for (const r of [current, next, confirm]) if (r.current) r.current.value = '';
    const [old, value, again] = values as [string, string, string];
    setDone(false);
    if (needsCurrent && old === '') return setProblem({ kind: 'local', text: s.currentEmpty });
    if (value === '') return setProblem({ kind: 'local', text: s.empty });
    if (value !== again) return setProblem({ kind: 'local', text: s.mismatch });
    setPending(true);
    setProblem(null);
    const result = await controller.changePassword(needsCurrent ? old : null, value);
    setPending(false);
    if (result.ok) {
      setDone(true);
      onDone?.();
      return;
    }
    if (result.kind === 'throttled') return wait(result.retryAfter);
    const error = result.kind === 'error' ? result.error : null;
    if (error instanceof ApiError && error.code === 'PASSWORD_INCORRECT') return setProblem({ kind: 'local', text: s.incorrect });
    if (error instanceof ApiError && error.status === 409) return setProblem({ kind: 'local', text: s.conflict });
    // 422 VALIDATION_FAILED carries the server's rule text; describeError shows it as plain text.
    setProblem({ kind: 'server', error: describeError(error) });
  }

  const titleId = `${uid}-title`;
  const identifier = user.email ?? user.username;
  if (identifier === null) return <LoginEmailForm controller={controller} onDone={() => { setEmailSet(true); onDone?.(); }} />;
  const blocked = remaining > 0;
  return <section className="panel" aria-labelledby={titleId}>
    <h1 id={titleId}>{forced ? s.forcedTitle : s.title}</h1>
    {emailSet && <p role="status">{s.emailDone}</p>}
    {forced && <p className="notice">{s.forcedIntro}</p>}
    <form className="form-grid" onSubmit={submit} noValidate aria-labelledby={titleId}>
      {/* Lets password managers attach the new password to the right account. */}
      <input type="text" name="username" autoComplete="username" value={identifier} readOnly hidden />
      {needsCurrent && <div className="field">
        <label htmlFor={`${uid}-current`}>{s.current}</label>
        <input id={`${uid}-current`} ref={current} type="password" autoComplete="current-password" maxLength={512} />
      </div>}
      <div className="field">
        <label htmlFor={`${uid}-next`}>{s.next}</label>
        <input id={`${uid}-next`} ref={next} type="password" autoComplete="new-password" maxLength={512} aria-describedby={`${uid}-rules`} />
        <small id={`${uid}-rules`} className="small">{s.rules}</small>
      </div>
      <div className="field">
        <label htmlFor={`${uid}-confirm`}>{s.confirm}</label>
        <input id={`${uid}-confirm`} ref={confirm} type="password" autoComplete="new-password" maxLength={512} />
      </div>
      <p className="small">{s.effect}</p>
      <button type="submit" className="primary" disabled={pending || blocked} aria-busy={pending}>{pending ? s.submitting : s.submit}</button>
      <div aria-live="polite">
        {blocked && <p role="alert" className="error">{s.throttled(remaining)}</p>}
        {!blocked && problem?.kind === 'local' && <p role="alert" className="error">{problem.text}</p>}
        {!blocked && problem?.kind === 'server' && <ErrorNote error={problem.error} />}
        {done && <p role="status">{s.done}</p>}
      </div>
    </form>
  </section>;
}

// A login-link-only account (the first administrator `codeye up` creates) chooses the email and password it signs in
// with from now on. The rules are those of sign-up; the password stays in the inputs and is cleared on every submit.
function LoginEmailForm({ controller, onDone }: { controller: SessionController; onDone: () => void }) {
  const next = useRef<HTMLInputElement>(null);
  const confirm = useRef<HTMLInputElement>(null);
  const [email, setEmail] = useState('');
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState<Problem | null>(null);
  const uid = useId();
  const s = t.accounts.password;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const [value, again] = [next, confirm].map(r => r.current?.value ?? '') as [string, string];
    for (const r of [next, confirm]) if (r.current) r.current.value = '';
    if (email.trim() === '') return setProblem({ kind: 'local', text: s.emailEmpty });
    if (value === '') return setProblem({ kind: 'local', text: s.empty });
    if (value !== again) return setProblem({ kind: 'local', text: s.mismatch });
    setPending(true);
    setProblem(null);
    const result = await controller.setLoginEmail(email.trim(), value);
    setPending(false);
    if (result.ok) return onDone();
    const error = result.kind === 'error' ? result.error : null;
    if (error instanceof ApiError && error.code === 'EMAIL_TAKEN') return setProblem({ kind: 'local', text: s.emailTaken });
    if (error instanceof ApiError && error.status === 409) return setProblem({ kind: 'local', text: s.emailConflict });
    // 422 VALIDATION_FAILED carries the server's rule text.
    setProblem({ kind: 'server', error: describeError(error) });
  }

  const titleId = `${uid}-title`;
  return <section className="panel" aria-labelledby={titleId}>
    <h1 id={titleId}>{s.emailTitle}</h1>
    <p className="notice">{s.emailIntro}</p>
    <form className="form-grid" onSubmit={submit} noValidate aria-labelledby={titleId}>
      <div className="field">
        <label htmlFor={`${uid}-email`}>{s.emailLabel}</label>
        <input id={`${uid}-email`} type="email" name="username" autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={254}
          value={email} onChange={e => setEmail(e.target.value)} aria-describedby={`${uid}-email-help`} />
        <small id={`${uid}-email-help`} className="small">{s.emailHelp}</small>
      </div>
      <div className="field">
        <label htmlFor={`${uid}-next`}>{s.next}</label>
        <input id={`${uid}-next`} ref={next} type="password" autoComplete="new-password" maxLength={512} aria-describedby={`${uid}-rules`} />
        <small id={`${uid}-rules`} className="small">{s.rules}</small>
      </div>
      <div className="field">
        <label htmlFor={`${uid}-confirm`}>{s.confirm}</label>
        <input id={`${uid}-confirm`} ref={confirm} type="password" autoComplete="new-password" maxLength={512} />
      </div>
      <p className="small">{s.emailEffect}</p>
      <button type="submit" className="primary" disabled={pending} aria-busy={pending}>{pending ? s.emailSubmitting : s.emailSubmit}</button>
      <div aria-live="polite">
        {problem?.kind === 'local' && <p role="alert" className="error">{problem.text}</p>}
        {problem?.kind === 'server' && <ErrorNote error={problem.error} />}
      </div>
    </form>
  </section>;
}
