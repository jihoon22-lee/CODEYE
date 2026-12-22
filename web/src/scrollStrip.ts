import { useLayoutEffect, useRef } from 'react';

// Room left beside the chosen tab, so the arrow at the edge of the strip (style.css, .scroll-strip)
// does not cover it.
const EDGE = 36;

// Marks which side of a sideways scrolling element has more behind it (data-more-before, -after);
// the style shows it there. Returns what stops the marking.
export function markMore(strip: HTMLElement): () => void {
  const mark = () => {
    const rest = strip.scrollWidth - strip.clientWidth;
    // Less than two pixels is rounding, not content.
    strip.toggleAttribute('data-more-before', rest > 1 && strip.scrollLeft > 1);
    strip.toggleAttribute('data-more-after', rest > 1 && strip.scrollLeft < rest - 1);
  };
  mark();
  strip.addEventListener('scroll', mark, { passive: true });
  const sizes = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(mark);
  sizes?.observe(strip);
  for (const item of strip.children) sizes?.observe(item);
  return () => { strip.removeEventListener('scroll', mark); sizes?.disconnect(); };
}

// A row of tabs that scrolls sideways when the screen is narrow: the chosen tab stays in view and
// the edges say where more tabs are. The class of the element is .scroll-strip.
export function useTabStrip<T extends HTMLElement>(chosen: string) {
  const ref = useRef<T>(null);
  useLayoutEffect(() => {
    const strip = ref.current;
    if (!strip) return;
    const tab = strip.querySelector('[aria-selected="true"], [aria-current="page"]');
    if (tab && strip.scrollWidth > strip.clientWidth) {
      const item = tab.getBoundingClientRect(), view = strip.getBoundingClientRect();
      if (item.left < view.left + EDGE) strip.scrollLeft += item.left - view.left - EDGE;
      else if (item.right > view.right - EDGE) strip.scrollLeft += item.right - view.right + EDGE;
    }
    return markMore(strip);
  }, [chosen]);
  return ref;
}
