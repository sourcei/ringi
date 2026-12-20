import type { ReactNode } from "react";

/** Line icons drawn on a 24-unit grid with a 1.6 stroke, to sit beside text. */
function Icon({ children }: { children: ReactNode }) {
  return (
    <svg className="icon" viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

const icons: Record<string, () => ReactNode> = {
  "/": () => (
    <Icon>
      <path d="M4 10.5 12 4l8 6.5V20h-5v-6H9v6H4z" />
    </Icon>
  ),
  "/attendance": () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M12 7.5V12l3 2" />
    </Icon>
  ),
  "/leave": () => (
    <Icon>
      <rect x="4" y="5" width="16" height="15" rx="2.5" />
      <path d="M4 10h16M9 3v4M15 3v4M9.5 14.5l5 3M14.5 14.5l-5 3" />
    </Icon>
  ),
  "/inbox": () => (
    <Icon>
      <path d="M4 13.5 6.5 5h11L20 13.5V19H4z" />
      <path d="M4 13.5h4.5a3.5 3.5 0 0 0 7 0H20" />
    </Icon>
  ),
  "/me": () => (
    <Icon>
      <circle cx="12" cy="8.5" r="3.5" />
      <path d="M5 20a7 7 0 0 1 14 0" />
    </Icon>
  ),
  "/people": () => (
    <Icon>
      <circle cx="9" cy="9" r="3" />
      <path d="M3.5 19a5.5 5.5 0 0 1 11 0M15.5 6.2a3 3 0 0 1 0 5.6M17 14.2a5.5 5.5 0 0 1 3.5 4.8" />
    </Icon>
  ),
  "/reports": () => (
    <Icon>
      <path d="M5 20V11M10 20V5M15 20v-6M20 20V8" />
    </Icon>
  ),
  "/admin": () => (
    <Icon>
      <path d="M4 7h9M17 7h3M4 17h3M11 17h9" />
      <circle cx="15" cy="7" r="2" />
      <circle cx="9" cy="17" r="2" />
    </Icon>
  ),
  "/organisations": () => (
    <Icon>
      <path d="M4 20V6l7-2v16M11 9h9v11M7 8v.01M7 12v.01M7 16v.01M15 13v.01M15 16.5v.01" />
      <path d="M3 20h18" />
    </Icon>
  ),
  "/notifications": () => (
    <Icon>
      <path d="M12 3.5a5.5 5.5 0 0 0-5.5 5.5v3.6L5 15.5V17h14v-1.5l-1.5-2.9V9A5.5 5.5 0 0 0 12 3.5ZM10 19.5a2 2 0 0 0 4 0" />
    </Icon>
  ),
  more: () => (
    <Icon>
      <circle cx="6" cy="12" r="1.2" />
      <circle cx="12" cy="12" r="1.2" />
      <circle cx="18" cy="12" r="1.2" />
    </Icon>
  ),
  signOut: () => (
    <Icon>
      <path d="M14 4h4a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-4M10 16l-4-4 4-4M6 12h10" />
    </Icon>
  ),
  install: () => (
    <Icon>
      <path d="M12 4v11M7.5 10.5 12 15l4.5-4.5M5 19h14" />
    </Icon>
  ),
  close: () => (
    <Icon>
      <path d="M6 6l12 12M18 6 6 18" />
    </Icon>
  ),
};

/** A navigation or action icon by name (a route path, or a word like "more"). */
export function NavIcon({ name }: { name: string }) {
  return <>{icons[name]?.()}</>;
}

/**
 * The Ringi mark: two uprights joined by a bar that is a shift on a day,
 * with a dot for "now".
 */
export function Mark({ size = 28 }: { size?: number }) {
  return (
    <svg className="mark" viewBox="0 0 32 32" width={size} height={size} aria-hidden="true" focusable="false">
      <rect width="32" height="32" rx="9" fill="var(--hx-night)" />
      <path d="M10 8v16M22 8v16" stroke="var(--hx-on-night)" strokeWidth="2.6" strokeLinecap="round" />
      <rect x="10" y="14.7" width="12" height="2.6" rx="1.3" fill="var(--hx-on-night)" />
      <circle cx="16" cy="9.5" r="2" fill="var(--hx-now)" />
    </svg>
  );
}
