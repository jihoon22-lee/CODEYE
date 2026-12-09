import { ko as t } from './locales/ko';

// The one link of a screen to the section of the written guide (docs/GUIDE.md) that holds the
// explanation the screen does not repeat. It sits at the right end of the screen's heading row.
export function HelpLink({ href }: { href: string }) {
  return <a className="help-link small" href={href} target="_blank" rel="noopener noreferrer">{t.help.label}</a>;
}
