import { useId } from "react";
import { useTranslation } from "react-i18next";

import { useTheme, type Theme } from "../theme";

const OPTIONS: Theme[] = ["system", "light", "dark"];

function ThemeIcon({ theme }: { theme: Theme }) {
  const common = { width: 16, height: 16, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round" as const, strokeLinejoin: "round" as const, "aria-hidden": true };
  if (theme === "light")
    return (
      <svg {...common}>
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
      </svg>
    );
  if (theme === "dark")
    return (
      <svg {...common}>
        <path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5Z" />
      </svg>
    );
  return (
    <svg {...common}>
      <rect x="3" y="4" width="18" height="12" rx="2" />
      <path d="M8 20h8M12 16v4" />
    </svg>
  );
}

/**
 * System, light or dark, remembered on this device. Native radio buttons, so
 * arrow keys and screen readers work as for any choice of one.
 * `compact` hides the visible legend (the rail and the More sheet);
 * `iconOnly` also hides the option names visually (kept for screen readers,
 * shown as a tooltip).
 */
export function ThemeSwitch({ compact = false, iconOnly = false }: { compact?: boolean; iconOnly?: boolean }) {
  const { t } = useTranslation();
  const [theme, setTheme] = useTheme();
  const name = useId();
  return (
    <fieldset className={["theme-switch", compact && "theme-switch--compact", iconOnly && "theme-switch--icons"].filter(Boolean).join(" ")}>
      <legend className={compact ? "hx-visually-hidden" : "theme-switch__legend"}>{t("theme.label")}</legend>
      <div className="theme-switch__options">
        {OPTIONS.map((option) => (
          <label key={option} className="theme-switch__option" title={iconOnly ? t(`theme.${option}`) : undefined}>
            <input type="radio" name={name} value={option} checked={theme === option} onChange={() => setTheme(option)} />
            <ThemeIcon theme={option} />
            <span className={iconOnly ? "hx-visually-hidden" : undefined}>{t(`theme.${option}`)}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
