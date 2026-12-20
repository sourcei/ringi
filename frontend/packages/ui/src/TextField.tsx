import { useId, type InputHTMLAttributes } from "react";

export interface TextFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string;
  hint?: string;
}

export function TextField({ label, error, hint, id, className, ...rest }: TextFieldProps) {
  const generated = useId();
  const inputId = id ?? generated;
  const describedBy = error ? `${inputId}-error` : hint ? `${inputId}-hint` : undefined;
  return (
    <div className={["hx-field", className].filter(Boolean).join(" ")}>
      <label htmlFor={inputId} className="hx-field__label">
        {label}
      </label>
      <input
        {...rest}
        id={inputId}
        className="hx-field__input"
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
      />
      {error ? (
        <p id={`${inputId}-error`} className="hx-field__error">
          {error}
        </p>
      ) : hint ? (
        <p id={`${inputId}-hint`} className="hx-field__hint">
          {hint}
        </p>
      ) : null}
    </div>
  );
}
