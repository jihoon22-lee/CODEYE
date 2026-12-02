// Applies the user's light or dark choice before the app draws (web/src/theme.ts writes it).
// A same-origin classic script: the Content-Security-Policy allows no inline script. Without a
// choice the page follows the system setting (internal/report/reportui/tokens.css).
(function () {
  try {
    var choice = window.localStorage.getItem('codeye.theme');
    if (choice === 'light' || choice === 'dark') document.documentElement.setAttribute('data-theme', choice);
  } catch (e) { /* storage refused: follow the system setting */ }
})();
