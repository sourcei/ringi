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
  "/todos": () => (
    <Icon>
      <path d="M4.5 6.5l1.5 1.5 3-3M4.5 12.5l1.5 1.5 3-3M4.5 18.5l1.5 1.5 3-3M12 7h8M12 13h8M12 19h5" />
    </Icon>
  ),
  "/projects": () => (
    <Icon>
      <rect x="4" y="4" width="4.5" height="16" rx="1.5" />
      <rect x="10" y="4" width="4.5" height="10" rx="1.5" />
      <rect x="16" y="4" width="4.5" height="13" rx="1.5" />
    </Icon>
  ),
  "/timesheets": () => (
    <Icon>
      <rect x="4" y="4" width="16" height="16" rx="2.5" />
      <path d="M4 9.5h16M9.5 9.5V20M13 13.5h4M13 16.5h2.5" />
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

/** Path data for the letter R inside the Ringi seal (viewBox 0 0 100 100). */
const markLetter =
  "M23.06 14.84 22.87 15.04 22.83 15.60 22.86 31.79 23.06 32.28 51.95 32.37 53.91 32.61 55.44 33.15 56.42 33.68 57.73 34.72 58.65 35.73 59.55 37.09 60.08 38.35 60.42 39.74 60.52 41.14 60.40 42.95 59.83 44.77 58.96 46.30 57.87 47.56 56.00 48.96 54.19 49.78 52.79 50.07 51.12 50.06 50.12 49.79 49.44 49.27 39.06 38.76 36.18 35.98 35.76 35.78 33.84 37.51 24.78 46.58 23.75 47.70 23.86 48.12 59.60 84.68 61.03 85.21 64.10 85.25 71.07 85.24 72.33 84.97 72.87 84.68 87.99 69.47 88.02 69.19 87.82 68.93 84.19 65.33 83.91 65.22 83.45 65.56 69.96 79.05 69.12 79.19 62.70 79.15 62.38 78.96 58.93 75.46 33.95 49.91 32.20 47.98 32.48 47.42 34.79 45.05 35.50 44.35 35.90 44.22 46.44 54.82 47.63 55.70 48.19 55.93 49.58 56.21 52.79 56.20 55.65 55.65 58.09 54.72 59.90 53.70 60.89 52.96 62.98 50.89 64.24 49.15 65.04 47.70 65.87 45.74 66.15 44.77 66.45 43.09 66.52 41.70 66.47 39.94 66.21 38.35 65.88 36.81 65.30 35.28 63.94 32.76 62.42 30.94 59.91 28.85 57.75 27.60 55.16 26.72 53.63 26.46 51.95 26.36 29.06 26.32 28.83 25.92 28.83 22.44 28.90 21.04 29.34 20.85 52.09 20.84 55.44 21.18 58.51 22.01 60.33 22.81 62.46 23.97 64.65 25.55 65.87 26.62 68.11 29.27 69.56 31.65 70.67 34.02 71.50 36.81 71.83 38.90 71.96 41.42 71.77 44.03 70.94 47.56 70.10 49.75 68.73 52.30 67.31 54.21 64.92 56.63 63.12 58.09 61.15 59.28 59.21 60.18 56.84 60.99 53.77 61.66 53.48 61.93 53.75 62.35 65.74 74.63 67.31 76.05 67.59 75.97 68.14 75.47 71.22 72.40 71.49 71.98 71.21 71.54 64.63 64.86 64.47 64.45 67.86 62.04 70.31 59.84 72.05 57.88 73.93 55.23 75.43 52.58 76.76 49.23 77.35 47.00 77.83 43.93 77.95 42.11 77.90 38.90 77.62 36.67 77.08 34.30 76.24 31.79 75.40 29.80 74.80 28.58 73.34 26.20 72.61 25.20 70.26 22.58 68.52 20.90 66.75 19.54 64.52 18.18 62.14 17.00 59.98 16.15 58.09 15.60 55.44 15.07 52.37 14.83ZM22.92 52.96 22.92 85.04 23.20 85.24 23.90 85.26 39.95 85.20 40.11 85.10 40.20 84.68 40.14 70.31 35.76 65.83 34.37 64.62 34.23 64.86 34.19 66.82 34.17 78.96 33.81 79.16 29.02 79.10 28.88 78.68 28.84 58.72 23.34 53.05 23.06 52.87Z";

/**
 * The Ringi mark: a vermilion seal with an inlined R. Brand colours are fixed,
 * so the mark looks the same in light and dark themes.
 */
export function Mark({ size = 28 }: { size?: number }) {
  return (
    <svg className="mark" viewBox="0 0 100 100" width={size} height={size} aria-hidden="true" focusable="false">
      <circle cx="50" cy="50" r="50" fill="#c43828" />
      <path d={markLetter} fill="#f8f6f1" fillRule="evenodd" />
    </svg>
  );
}
