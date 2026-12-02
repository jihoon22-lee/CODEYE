// The CODEYE mark: the same eye as web/public/favicon.svg and the report's eye icon
// (internal/report/reportui/icons/eye.svg). It takes the text colour, so it follows the theme.
export function Mark({ className }: { className?: string }) {
  return <svg className={className} viewBox="0 0 24 24" width="24" height="24" aria-hidden="true" focusable="false"
    fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M2.5 12c2.6 -4.6 5.8 -7 9.5 -7s6.9 2.4 9.5 7c-2.6 4.6 -5.8 7 -9.5 7s-6.9 -2.4 -9.5 -7z" />
    <circle cx="12" cy="12" r="3.6" />
    <circle cx="12" cy="12" r="1.2" fill="currentColor" stroke="none" />
  </svg>;
}
