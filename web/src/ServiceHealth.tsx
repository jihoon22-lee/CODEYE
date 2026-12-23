import type { CertificateStatus, SelfRecovery, ServiceRecovery } from './api';
import { formatInstant, label } from './format';
import { ko } from './locales/ko';

const t = ko.accounts.admin.health;

// The top of the administrator's service tab (A135): the served certificate's end date, warned within 30
// days and more strongly once expired, and the service watch's latest automatic recoveries. Every state comes
// from the server's structured record; a failed or unconfirmed recovery is never shown as recovered.
export function ServiceHealth({ tls, recovery }: { tls: CertificateStatus | null | undefined; recovery: SelfRecovery | null | undefined }) {
  if (!tls && !recovery) return null;
  return <section className="panel" aria-labelledby="service-health-title" data-service-health>
    <h3 id="service-health-title">{t.title}</h3>
    {tls && <Certificate tls={tls} />}
    {recovery && <Recoveries recovery={recovery} />}
  </section>;
}

function Certificate({ tls }: { tls: CertificateStatus }) {
  // The certificate's UTC date, as codeye status prints it.
  const date = tls.not_after ? tls.not_after.slice(0, 10) : '';
  const days = tls.days_remaining ?? 0;
  switch (tls.state) {
    case 'expired':
      return <p role="alert" className="notice tone-bad" data-cert="expired">{t.certExpired(date, -days)}<br /><small className="small">{t.certPath(tls.path)}</small></p>;
    case 'expiring':
      return <p role="alert" className="notice" data-cert="expiring">{t.certExpiring(date, days)}<br /><small className="small">{t.certPath(tls.path)}</small></p>;
    case 'unreadable':
      return <p role="alert" className="notice tone-bad" data-cert="unreadable">{t.certUnreadable(label(t.certReasons, tls.reason ?? ''))}<br /><small className="small">{t.certPath(tls.path)}</small></p>;
  }
  return <p className="small" data-cert="valid">{t.certValid(date, days)}</p>;
}

function Recoveries({ recovery: r }: { recovery: SelfRecovery }) {
  const failed = r.recoveries.filter(x => x.outcome !== 'recovered').length;
  return <div data-self-recovery>
    <h4>{t.recoveryTitle}</h4>
    {r.record_unreadable && <p role="alert" className="notice tone-bad">{t.recoveryUnreadable}</p>}
    {r.gave_up && <p role="alert" className="notice tone-bad" data-gave-up>
      {t.recoveryGaveUp(formatInstant(r.gave_up.at), label(t.giveUpReasons, r.gave_up.reason), r.gave_up.attempts)}</p>}
    {r.operator_stop && <p className="small" data-operator-stop>{t.operatorStop(formatInstant(r.operator_stop.at))}</p>}
    {!r.record_unreadable && r.recoveries.length === 0 && <p className="small">{t.recoveryNone}</p>}
    {failed > 0 && <p className="small" data-recovery-failed-count><span className="badge tone-bad">{t.failedCount(failed)}</span></p>}
    {r.recoveries.length > 0 && <div className="table stack"><table role="table">
      <caption>{t.caption}</caption>
      <thead role="rowgroup"><tr role="row">{t.columns.map(c => <th key={c} scope="col" role="columnheader">{c}</th>)}</tr></thead>
      <tbody role="rowgroup">{r.recoveries.map(x => <Row key={x.noticed_at} r={x} />)}</tbody>
    </table></div>}
  </div>;
}

function Row({ r }: { r: ServiceRecovery }) {
  const tone = r.outcome === 'recovered' ? 'tone-ok' : r.outcome === 'in_progress' ? 'tone-info' : 'tone-bad';
  return <tr role="row" data-outcome={r.outcome}>
    <td role="cell" data-label={t.columns[0]}>{formatInstant(r.noticed_at)}</td>
    <td role="cell" data-label={t.columns[1]}>{r.found.map(f => label(t.found, f)).join(', ')}{r.unit_result && <> <small className="small">({t.unitResult(r.unit_result)})</small></>}</td>
    <td role="cell" data-label={t.columns[2]}><span className={`badge ${tone}`}>{label(t.outcomes, r.outcome)}</span>{r.detail && <> <small className="small">{r.detail}</small></>}</td>
    <td role="cell" data-label={t.columns[3]}>{r.running_again_at ? formatInstant(r.running_again_at) : t.notRunningAgain}</td>
  </tr>;
}
