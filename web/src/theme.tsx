import { createElement, useId, useState } from 'react';
import { ko } from './locales/ko';

// The colour theme: the system setting (default), or the user's light or dark choice, kept in
// this browser. public/theme.js reads the same key before the app draws, so there is no flash.
export const THEME_KEY = 'codeye.theme';
export const THEME_CHOICES = ['system', 'light', 'dark'] as const;
export type ThemeChoice = (typeof THEME_CHOICES)[number];

function storage(): Storage | null {
  try { return window.localStorage; } catch { return null; }
}

export function readThemeChoice(): ThemeChoice {
  let value: string | null = null;
  try { value = storage()?.getItem(THEME_KEY) ?? null; } catch { /* refused */ }
  return value === 'light' || value === 'dark' ? value : 'system';
}

export function applyThemeChoice(choice: ThemeChoice, root: HTMLElement = document.documentElement) {
  if (choice === 'system') delete root.dataset.theme;
  else root.dataset.theme = choice;
}

export function saveThemeChoice(choice: ThemeChoice) {
  try {
    if (choice === 'system') storage()?.removeItem(THEME_KEY);
    else storage()?.setItem(THEME_KEY, choice);
  } catch { /* the choice still applies to this page */ }
  applyThemeChoice(choice);
}

const t = ko.theme;

// The account screen's field: three radio buttons that apply at once.
export function ThemeChoiceField() {
  const [choice, setChoice] = useState<ThemeChoice>(readThemeChoice);
  const id = useId();
  const pick = (next: ThemeChoice) => { saveThemeChoice(next); setChoice(next); };
  return createElement('fieldset', { className: 'theme-choice', 'aria-describedby': `${id}-note` },
    createElement('legend', null, t.label),
    THEME_CHOICES.map(value => createElement('label', { key: value, className: 'inline' },
      createElement('input', { type: 'radio', name: `${id}-theme`, value, checked: choice === value, onChange: () => pick(value) }),
      ' ', t.choices[value])),
    createElement('p', { id: `${id}-note`, className: 'small' }, t.note));
}
