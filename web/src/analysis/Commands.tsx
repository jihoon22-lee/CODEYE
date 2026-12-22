import { useEffect, useId, useState } from 'react';
import { analysisFileURL } from '../analysisReport';
import { ApiError } from '../api';
import { describeError, label, type ErrorText } from '../format';
import { analysisKo } from '../locales/analysis-ko';
import { reportKo } from '../locales/report-ko';
import { State, stageTitle, useAnalysis, type Tone } from './context';
import type { AnalysisCommand, SavedFile } from './model';

const t = analysisKo.command;
// How much of a long output shows before the reader asks for the rest: its first and last lines.
const HEAD = 12, TAIL = 20;

// Whether the command ended as a program that worked: exit code 0, or ended on purpose after it was up.
function commandTone(c: AnalysisCommand): Tone {
  if (c.state === 'not_started') return 'bad';
  if (c.state === 'running') return 'warn';
  if (c.state === 'exited' && c.exit !== null) return c.exit === 0 ? 'ok' : 'bad';
  if (c.state === 'exited' && c.signal) return 'bad';
  return 'plain';
}
export function CommandState({ c }: { c: AnalysisCommand }) {
  const parts = [c.exit === null || c.state !== 'exited' ? label(t.states, c.state) : t.exit(c.exit)];
  if (c.signal) parts.push(t.signal(c.signal));
  if (c.ready !== undefined) parts.push(c.ready ? t.ready : t.notReady);
  const tone = commandTone(c);
  return <State tone={tone} icon={tone === 'ok' ? '✓' : tone === 'bad' ? '✕' : undefined} data-command-state={c.state}>{parts.join(' · ')}</State>;
}

// The numbers of the commands a statement rests on. A number opens its command below the row.
export function CommandRefs({ ids }: { ids: string[] }) {
  const { commands } = useAnalysis();
  const [open, setOpen] = useState<string | null>(null);
  const panel = useId();
  if (ids.length === 0) return null;
  const shown = open === null ? undefined : commands.get(open);
  return <div className="an-commands">
    <div className="an-command-refs">{[...new Set(ids)].map(id => commands.has(id)
      ? <button key={id} type="button" className="an-command-ref" aria-label={t.open(id)} aria-expanded={open === id} aria-controls={open === id ? panel : undefined}
          onClick={() => setOpen(open === id ? null : id)}>{id}</button>
      : <span key={id} className="an-command-ref missing">{t.missing(id)}</span>)}</div>
    {shown && <div id={panel} className="an-command-panel" role="region" aria-label={t.open(shown.id)}><CommandDetail c={shown} /></div>}
  </div>;
}

// One command: what it was for, the command itself, how it ended, its output and its screen.
export function CommandDetail({ c, title = true }: { c: AnalysisCommand; title?: boolean }) {
  return <div className="an-command" data-command={c.id}>
    {title && <p className="an-command-title"><b>{c.id}</b> {c.purpose}</p>}
    <pre className="an-command-line" tabIndex={0} aria-label={label(t.kinds, c.kind)}><code>{c.command}</code></pre>
    <p className="an-command-meta">
      {title && <CommandState c={c} />} <span>{label(t.kinds, c.kind)}</span> <span>{stageTitle(c.stage)}</span>
      {c.ended && <span>{duration(c.started, c.ended)}</span>}
    </p>
    {c.screen && <SavedScreen file={c.screen} alt={c.purpose ?? c.command} />}
    {c.output && <SavedOutput file={c.output} />}
  </div>;
}

export function duration(start?: string, end?: string): string {
  const seconds = (Date.parse(end ?? '') - Date.parse(start ?? '')) / 1000;
  if (!Number.isFinite(seconds) || seconds < 0) return '';
  return seconds < 1 ? t.underSecond : reportKo.durationValue(Math.round(seconds));
}

export function SavedScreen({ file, alt }: { file: SavedFile; alt: string }) {
  const { report } = useAnalysis();
  const [failed, setFailed] = useState(false);
  if (!file.artifact) return <p className="an-saved-note">{t.notSaved(file.notSaved ?? '')}</p>;
  const url = analysisFileURL(report.runID, file.artifact);
  const name = file.name ?? alt;
  if (failed) return <p className="an-saved-note" role="note">{t.screenFailed} <button type="button" className="linklike" onClick={() => setFailed(false)}>{t.retry}</button></p>;
  return <figure className="an-screen">
    <a href={url} target="_blank" rel="noopener noreferrer" aria-label={`${t.screen(name)} ${t.openScreen}`}>
      <img src={url} alt={t.screen(alt)} loading="lazy" onError={() => setFailed(true)} /></a>
    <figcaption>{name}</figcaption>
  </figure>;
}

type Output = { state: 'loading' } | { state: 'removed' } | { state: 'failed'; error: ErrorText } | { state: 'ready'; text: string };

function SavedOutput({ file }: { file: SavedFile }) {
  const { report, api } = useAnalysis();
  const [output, setOutput] = useState<Output>({ state: 'loading' });
  const [asked, setAsked] = useState(0);
  const [whole, setWhole] = useState(false);
  const artifact = file.artifact;
  useEffect(() => {
    if (!api || !artifact || file.bytes === 0) return;
    const controller = new AbortController();
    setOutput({ state: 'loading' });
    api.getAnalysisFile(report.runID, artifact, controller.signal).then(
      text => setOutput({ state: 'ready', text }),
      error => {
        if (controller.signal.aborted) return;
        // 410: the retention period of saved files is over, so asking again brings nothing.
        setOutput(error instanceof ApiError && error.status === 410 ? { state: 'removed' } : { state: 'failed', error: describeError(error) });
      });
    return () => controller.abort();
  }, [api, report.runID, artifact, file.bytes, asked]);
  if (file.bytes === 0) return <p className="an-saved-note">{t.noOutput}</p>;
  const head = <p className="an-output-title"><b>{t.output}</b> <span>{t.bytes(file.bytes)}</span></p>;
  if (!artifact) return <div className="an-output">{head}<p className="an-saved-note">{t.notSaved(file.notSaved ?? '')}</p></div>;
  if (!api) return <div className="an-output">{head}</div>;
  if (output.state === 'loading') return <div className="an-output">{head}<p className="an-saved-note" role="status">{t.loading}</p></div>;
  if (output.state === 'removed') return <div className="an-output">{head}<p className="an-saved-note">{t.removed}</p></div>;
  if (output.state === 'failed') return <div className="an-output">{head}<p className="an-saved-note" role="alert">{t.failed} {output.error.message}{' '}
    <button type="button" className="linklike" onClick={() => setAsked(asked + 1)}>{t.retry}</button></p></div>;
  const rows = output.text.replace(/\n$/, '').split('\n');
  const long = rows.length > HEAD + TAIL;
  const middle = rows.length - HEAD - TAIL;
  return <div className="an-output">
    {head}
    {file.cut && <p className="an-saved-note">{t.cut}</p>}
    {long && !whole ? <>
      <pre tabIndex={0} aria-label={t.output}><code>{rows.slice(0, HEAD).join('\n')}</code></pre>
      <p className="an-output-middle"><span>{t.middle(middle)}</span> <button type="button" className="linklike" onClick={() => setWhole(true)}>{t.whole}</button></p>
      <pre tabIndex={0} aria-label={t.output}><code>{rows.slice(-TAIL).join('\n')}</code></pre>
    </> : <pre className={long ? 'an-output-whole' : undefined} tabIndex={0} aria-label={t.output}><code>{output.text}</code></pre>}
    {long && whole && <p className="an-output-middle"><button type="button" className="linklike" onClick={() => setWhole(false)}>{t.ends}</button></p>}
  </div>;
}

// Every command of one stage, each a fold with its number, purpose and end.
export function CommandList({ commands }: { commands: AnalysisCommand[] }) {
  return <ul className="an-command-list">{commands.map(c => <li key={c.id}><CommandFold c={c} /></li>)}</ul>;
}
function CommandFold({ c }: { c: AnalysisCommand }) {
  const [open, setOpen] = useState(false);
  return <details open={open} onToggle={e => setOpen(e.currentTarget.open)}>
    <summary><b className="an-command-number">{c.id}</b><span className="an-command-purpose">{c.purpose ?? c.command}</span><CommandState c={c} /></summary>
    {open && <CommandDetail c={c} title={false} />}
  </details>;
}
