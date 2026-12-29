import type { ReactNode } from 'react';
import { assessmentKo as k } from '../locales/assessment-ko';
import { analysisKo as t } from '../locales/analysis-ko';
import { ReportIcon } from '../ReportLayout';
import { useAnalysis } from './context';
import { RESULT_ITEMS, nothingLookedAt, pendingCount, type LookedAt, type ResultItem } from './model';
import { ReasonLines } from './NotDone';
import { LookedAtList, ToolResults } from './Problems';

const f = t.first;

// The six result items, always in the same order. An item with nothing in it says what was looked
// at; an item no stage could look at says so instead of a zero.
export function ResultCards() {
  const { analysis, findings } = useAnalysis();
  const { results } = analysis;
  return <><ul className="an-cards">{RESULT_ITEMS.map(item => {
    if (item === 'implementation') {
      const r = results[item];
      const m = analysis.assessment ? k.level : t.implementation.level;
      return <Card key={item} item={item} count={r.count > 0 ? f.features(r.count) : undefined} looked={r.lookedAt} text={r.text}
        detail={r.count > 0 && <span className="an-card-split"><span>{m.works} <b>{r.works}</b></span><span>{m.broken} <b>{r.broken}</b></span><span>{m.unchecked} <b>{r.unchecked}</b></span></span>}
        unseen={r.count === 0 || r.unchecked === r.count && nothingLookedAt(analysis, r.lookedAt)} />;
    }
    if (item === 'not_done') {
      const r = results[item];
      // Without a text of the summary stage the first reason the report gives stands for it.
      const first = r.text ? undefined : r.parts.find(x => x.reason);
      return <Card key={item} item={item} count={r.count > 0 ? f.count(r.count) : undefined} looked={[]} text={r.text} empty={f.nothing}
        detail={first && <ReasonLines reason={first.reason} unblock={first.unblock} />} />;
    }
    const r = results[item];
    const pending = analysis.assessment ? pendingCount(r, findings) : r.unconfirmed;
    return <Card key={item} item={item} count={r.count > 0 ? f.count(r.count) : undefined} looked={r.lookedAt} text={r.text} empty={f.none}
      unseen={r.count === 0 && nothingLookedAt(analysis, r.lookedAt)}
      detail={(pending > 0 || r.folded > 0 || r.outside.length > 0 || r.fixed.length > 0) && <span className="an-card-split">
        {r.folded > 0 && <><span>{f.listed(r.count - r.folded)}</span><span>{f.folded(r.folded)}</span></>}
        {pending > 0 && <span>{f.unconfirmed(pending)}</span>}{r.outside.length > 0 && <span>{f.outside(r.outside.length)}</span>}
        {r.fixed.length > 0 && <span>{f.fixed(r.fixed.length)}</span>}</span>} />;
  })}</ul><ToolResults /></>;
}

function Card({ item, count, looked, text, detail, empty, unseen = false }: {
  item: ResultItem; count?: string; looked: LookedAt[]; text?: string; detail?: ReactNode; empty?: string; unseen?: boolean;
}) {
  const { openItem } = useAnalysis();
  const name = t.items[item]!;
  return <li className="an-card" data-item={item} data-empty={count === undefined || undefined}>
    <button type="button" className="an-card-open" onClick={() => openItem(item)}>
      <span className="an-card-name">{name}</span>
      <b className="an-card-count" data-unseen={unseen || undefined}>{count ?? (unseen ? f.notLooked : empty)}</b>
      <ReportIcon name="jump" />
    </button>
    {detail}
    {text && <p className="an-card-text">{text}</p>}
    {count === undefined && looked.length > 0 && <div className="an-card-looked"><b>{unseen ? f.stagesOf : f.looked}</b><LookedAtList looked={looked} /></div>}
  </li>;
}
