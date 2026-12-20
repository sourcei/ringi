import { useId, type SelectHTMLAttributes } from "react";

export interface SelectOption {
  value: string;
  label: string;
}

export interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string;
  options: SelectOption[];
  /** Label for an empty first option; omit to require a choice. */
  placeholder?: string;
  error?: string;
  hint?: string;
}

export function SelectField({ label, options, placeholder, error, hint, id, className, ...rest }: SelectFieldProps) {
  const generated = useId();
  const selectId = id ?? generated;
  const describedBy = error ? `${selectId}-error` : hint ? `${selectId}-hint` : undefined;
  return (
    <div className={["hx-field", className].filter(Boolean).join(" ")}>
      <label htmlFor={selectId} className="hx-field__label">
        {label}
      </label>
      <select
        {...rest}
        id={selectId}
        className="hx-field__input hx-field__select"
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
      >
        {placeholder !== undefined && <option value="">{placeholder}</option>}
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      {error ? (
        <p id={`${selectId}-error`} className="hx-field__error">
          {error}
        </p>
      ) : hint ? (
        <p id={`${selectId}-hint`} className="hx-field__hint">
          {hint}
        </p>
      ) : null}
    </div>
  );
}
