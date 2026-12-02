// @vitest-environment jsdom
import bootstrap from '../public/theme.js?raw';
import indexHtml from '../index.html?raw';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ko as t } from './locales/ko';
import { THEME_KEY, ThemeChoiceField, applyThemeChoice, readThemeChoice, saveThemeChoice } from './theme';

const runBootstrap = () => new Function(bootstrap)();

beforeEach(() => { localStorage.clear(); delete document.documentElement.dataset.theme; });
afterEach(cleanup);

describe('theme bootstrap (public/theme.js)', () => {
  it('applies a stored light or dark choice before the app draws', () => {
    localStorage.setItem(THEME_KEY, 'dark');
    runBootstrap();
    expect(document.documentElement.dataset.theme).toBe('dark');
    localStorage.setItem(THEME_KEY, 'light');
    runBootstrap();
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('follows the system setting without a choice or with an unknown value', () => {
    runBootstrap();
    expect(document.documentElement.dataset.theme).toBeUndefined();
    localStorage.setItem(THEME_KEY, 'sepia');
    runBootstrap();
    expect(document.documentElement.dataset.theme).toBeUndefined();
  });

  it('does not fail where storage is refused', () => {
    const original = Object.getOwnPropertyDescriptor(window, 'localStorage')!;
    Object.defineProperty(window, 'localStorage', { configurable: true, get() { throw new Error('denied'); } });
    try {
      expect(runBootstrap).not.toThrow();
      expect(document.documentElement.dataset.theme).toBeUndefined();
    } finally {
      Object.defineProperty(window, 'localStorage', original);
    }
  });

  it('is a same-origin classic script in <head>, before the styles and the app (no flash, no inline script)', () => {
    const html = indexHtml;
    const head = html.slice(0, html.indexOf('</head>'));
    const tag = /<script src="\/theme\.js"><\/script>/.exec(head);
    expect(tag).not.toBeNull();
    expect(head.indexOf(tag![0])).toBeLessThan(html.indexOf('type="module"'));
    // No inline script anywhere: the Content-Security-Policy is default-src 'self'.
    expect(html.match(/<script(?![^>]*\bsrc=)[^>]*>/g)).toBeNull();
    expect(head).toContain('<meta name="color-scheme" content="light dark" />');
  });
});

describe('theme choice', () => {
  it('saves light and dark, and system removes the choice', () => {
    saveThemeChoice('dark');
    expect(localStorage.getItem(THEME_KEY)).toBe('dark');
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(readThemeChoice()).toBe('dark');
    saveThemeChoice('system');
    expect(localStorage.getItem(THEME_KEY)).toBeNull();
    expect(document.documentElement.dataset.theme).toBeUndefined();
    expect(readThemeChoice()).toBe('system');
  });

  it('reads an unknown stored value as the system setting', () => {
    localStorage.setItem(THEME_KEY, 'neon');
    expect(readThemeChoice()).toBe('system');
    applyThemeChoice('system');
    expect(document.documentElement.dataset.theme).toBeUndefined();
  });

  it('the account screen field shows the current choice and changes it at once', async () => {
    localStorage.setItem(THEME_KEY, 'light');
    render(<ThemeChoiceField />);
    const group = screen.getByRole('group', { name: t.theme.label });
    expect(group).toBeTruthy();
    expect((screen.getByRole('radio', { name: t.theme.choices.light }) as HTMLInputElement).checked).toBe(true);
    await act(async () => { fireEvent.click(screen.getByRole('radio', { name: t.theme.choices.dark })); });
    expect(localStorage.getItem(THEME_KEY)).toBe('dark');
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect((screen.getByRole('radio', { name: t.theme.choices.dark }) as HTMLInputElement).checked).toBe(true);
    await act(async () => { fireEvent.click(screen.getByRole('radio', { name: t.theme.choices.system })); });
    expect(localStorage.getItem(THEME_KEY)).toBeNull();
    expect(document.documentElement.dataset.theme).toBeUndefined();
  });
});
