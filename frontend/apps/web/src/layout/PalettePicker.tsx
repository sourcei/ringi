import type { Palette } from "../theme";
import { useId, type ReactNode } from "react";

/** A small live preview of a palette: page, a card with text, and the seal. */
function Swatch({ palette }: { palette: Palette }) {
  return (
    <span className="palette-swatch" data-palette={palette} aria-hidden="true">
      <span className="palette-swatch__card">
        <span className="palette-swatch__line" />
        <span className="palette-swatch__line palette-swatch__line--short" />
      </span>
      <span className="palette-swatch__seal" />
    </span>
  );
}

export interface PaletteOption<T extends string> {
  value: T;
  /** The palette to preview for this option. */
  preview: Palette;
  label: string;
  hint: ReactNode;
}

/**
 * A choice of colour palette, with a preview of each. Native radio buttons,
 * so arrow keys and screen readers work as for any choice of one.
 */
export function PalettePicker<T extends string>({
  legend,
  options,
  value,
  onChange,
  disabled,
}: {
  legend: string;
  options: PaletteOption<T>[];
  value: T;
  onChange: (v: T) => void;
  disabled?: boolean;
}) {
  const name = useId();
  return (
    <fieldset className="palette-picker" disabled={disabled}>
      <legend className="theme-switch__legend">{legend}</legend>
      <div className="palette-picker__options">
        {options.map((o) => (
          <label key={o.value} className="palette-picker__option">
            <input type="radio" name={name} value={o.value} checked={value === o.value} onChange={() => onChange(o.value)} />
            <Swatch palette={o.preview} />
            <span className="palette-picker__text">
              <span className="palette-picker__label">{o.label}</span>
              <span className="palette-picker__hint">{o.hint}</span>
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
