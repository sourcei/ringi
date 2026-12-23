import { useId, type InputHTMLAttributes, type ReactNode } from "react";

export interface TextFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string;
  hint?: string;
  /** A control inside the end of the box, such as a show-password button. */
  trailing?: ReactNode;
}

export function TextField({ label, error, hint, trailing, id, className, ...rest }: TextFieldProps) {
  const generated = useId();
  const inputId = id ?? generated;
  const describedBy = error ? `${inputId}-error` : hint ? `${inputId}-hint` : undefined;
  const input = (
    <input
      {...rest}
      id={inputId}
      className="hx-field__input"
      aria-invalid={error ? true : undefined}
      aria-describedby={describedBy}
    />
  );
  return (
    <div className={["hx-field", className].filter(Boolean).join(" ")}>
      <label htmlFor={inputId} className="hx-field__label">
        {label}
      </label>
      {trailing ? (
        <div className="hx-field__control">
          {input}
          <span className="hx-field__trailing">{trailing}</span>
        </div>
      ) : (
        input
      )}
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
