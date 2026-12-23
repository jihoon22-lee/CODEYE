import { useRef, useState } from 'react';
import { parseReport, type Check, type Report } from './doctor';
import { CopyText } from './CopyText';
import { HelpLink } from './HelpLink';
import { ko as t } from './locales/ko';

// Alternate view: reads a doctor JSON file locally. Nothing is uploaded or stored.
export function DoctorView() {
  const [report, setReport] = useState<Report | null>(null);
  const [error, setError] = useState(false);
  const importRevision = useRef(0);
  return <>
    <section className="page-head"><h1>{t.title}</h1><HelpLink href={t.help.doctor} /></section>
    <section className="panel" aria-labelledby="diagnostic"><h2 id="diagnostic">{t.diagnostic}</h2><p>{t.commandHelp}</p><p><CopyText text="codeye doctor --format json > doctor.json" /></p>
      <label className="file">{t.open}<input type="file" accept=".json,application/json" onChange={async event => {
        const file = event.target.files?.[0]; if (!file) return;
        const revision = ++importRevision.current;
        const input = event.currentTarget;
        input.value = '';
        setReport(null); setError(false);
        try {
          if (file.size > 1048576) throw new Error('size');
          const result = parseReport(await file.text());
          if (revision === importRevision.current) setReport(result);
        } catch { if (revision === importRevision.current) setError(true); }
      }} /></label><p className="small">{t.privacy}</p>
      <p className="small">{t.limitation}</p>
      {error && <p role="alert" className="error">{t.invalid}</p>}
      <div aria-live="polite">{report ? <>
        <h3>{t.device}</h3><p>{report.host.os} / {report.host.arch} · {report.host.logical_cpus} CPUs</p>
        <Checks checks={report.checks} />
      </> : <p>{t.empty}</p>}</div>
    </section>
  </>;
}

// What the analysis needs and did not find comes first, marked; a tool that is only missing has the
// same status and keeps its place.
function Checks({ checks }: { checks: Check[] }) {
  const first = checks.filter(c => c.blocking);
  return <>
    {first.length > 0 && <p className="notice">{t.fixFirstCount(first.length)}</p>}
    <div className="table"><table><caption>{t.checks}</caption><thead><tr>{t.columns.map(c => <th key={c} scope="col">{c}</th>)}</tr></thead><tbody>
      {[...first, ...checks.filter(c => !c.blocking)].map(c => <tr key={c.id}>
        <th scope="row">{c.id}</th><td>{t.statuses[c.status]}{c.blocking && <> <span className="badge tone-bad">{t.fixFirst}</span></>}</td><td>{c.reason}</td><td>{c.version ?? '—'}</td>
      </tr>)}
    </tbody></table></div>
  </>;
}
