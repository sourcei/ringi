import { useCallback, useSyncExternalStore } from "react";

/** Light or dark, chosen on this device. "system" follows the device setting. */
export type Theme = "system" | "light" | "dark";
/** A colour palette. Slate is the default for new organisations. */
export type Palette = "slate" | "paper";
/** The palette chosen on this device. "organisation" uses the organisation's default. */
export type PaletteChoice = "organisation" | Palette;

// Keep keys and colours in step with public/theme.js.
const THEME_KEY = "ringi.theme";
const PALETTE_KEY = "ringi.palette";
const ORG_PALETTE_KEY = "ringi.org-palette";
const COLORS: Record<Palette, { light: string; dark: string }> = {
  slate: { light: "#eceef1", dark: "#0e1016" },
  paper: { light: "#f5f3ee", dark: "#121110" },
};
const listeners = new Set<() => void>();

function get(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function put(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // Storage blocked: the choice lasts until the page is closed.
  }
}

const asPalette = (v: string | null): Palette | null => (v === "slate" || v === "paper" ? v : null);

function readTheme(): Theme {
  const v = get(THEME_KEY);
  return v === "light" || v === "dark" ? v : "system";
}

function readPaletteChoice(): PaletteChoice {
  return asPalette(get(PALETTE_KEY)) ?? "organisation";
}

function effectivePalette(): Palette {
  return asPalette(get(PALETTE_KEY)) ?? asPalette(get(ORG_PALETTE_KEY)) ?? "slate";
}

/** Applies the stored theme and palette to the document, as public/theme.js does on load. */
export function applyAppearance() {
  const root = document.documentElement;
  const theme = readTheme();
  const palette = effectivePalette();
  root.dataset.palette = palette;
  if (theme === "system") delete root.dataset.theme;
  else root.dataset.theme = theme;
  document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => {
    const mode = theme === "system" ? (m.media.includes("dark") ? "dark" : "light") : theme;
    m.setAttribute("content", COLORS[palette][mode]);
  });
}

function changed() {
  applyAppearance();
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  // Another tab changed the appearance.
  const onStorage = (e: StorageEvent) => {
    if (e.key !== THEME_KEY && e.key !== PALETTE_KEY && e.key !== ORG_PALETTE_KEY) return;
    applyAppearance();
    listener();
  };
  window.addEventListener("storage", onStorage);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", onStorage);
  };
}

/**
 * Records the organisation's default palette from the session, so the next
 * load starts in the right colours before the session arrives.
 */
export function setOrganisationPalette(palette: Palette) {
  if (get(ORG_PALETTE_KEY) === palette && document.documentElement.dataset.palette === effectivePalette()) return;
  put(ORG_PALETTE_KEY, palette);
  changed();
}

/** The current device theme and a setter that remembers it on this device. */
export function useTheme(): [Theme, (t: Theme) => void] {
  const theme = useSyncExternalStore(subscribe, readTheme, () => "system" as Theme);
  const set = useCallback((t: Theme) => {
    put(THEME_KEY, t === "system" ? null : t);
    changed();
  }, []);
  return [theme, set];
}

/** The palette chosen on this device and a setter that remembers it on this device. */
export function usePalette(): [PaletteChoice, (p: PaletteChoice) => void] {
  const choice = useSyncExternalStore(subscribe, readPaletteChoice, () => "organisation" as PaletteChoice);
  const set = useCallback((p: PaletteChoice) => {
    put(PALETTE_KEY, p === "organisation" ? null : p);
    changed();
  }, []);
  return [choice, set];
}
