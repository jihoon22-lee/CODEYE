import { Component, type ErrorInfo, type ReactNode } from 'react';
import { ko } from './locales/ko';

const t = ko.errorBoundary;

type Props = { children: ReactNode; resetKey: string; reload?: () => void };
type State = { failed: boolean; key: string };

// A render error in one screen leaves the header and navigation in place and says what to do,
// instead of blanking the page. Changing screens (resetKey) draws the new screen again. The
// exception's text is not shown: it may carry data from the server.
export class ErrorBoundary extends Component<Props, State> {
  state: State = { failed: false, key: this.props.resetKey };

  static getDerivedStateFromError(): Partial<State> {
    return { failed: true };
  }

  static getDerivedStateFromProps(props: Props, state: State): Partial<State> | null {
    return props.resetKey === state.key ? null : { failed: false, key: props.resetKey };
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    console.error('CODEYE screen failed to render', error, info.componentStack);
  }

  render() {
    if (!this.state.failed) return this.props.children;
    const reload = this.props.reload ?? (() => window.location.reload());
    return <section className="panel error-state" role="alert" aria-labelledby="render-failed-title">
      <h2 id="render-failed-title">{t.title}</h2>
      <p>{t.body}</p>
      <div className="actions"><button type="button" className="primary" onClick={reload}>{t.reload}</button></div>
    </section>;
  }
}
