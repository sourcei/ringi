import { useId, type TextareaHTMLAttributes } from "react";

export interface TextAreaFieldProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  label: string;
  error?: string;
  hint?: string;
}

export function TextAreaField({ label, error, hint, id, className, ...rest }: TextAreaFieldProps) {
  const generated = useId();
  const areaId = id ?? generated;
  const describedBy = error ? `${areaId}-error` : hint ? `${areaId}-hint` : undefined;
  return (
    <div className={["hx-field", className].filter(Boolean).join(" ")}>
      <label htmlFor={areaId} className="hx-field__label">
        {label}
      </label>
      <textarea
        {...rest}
        id={areaId}
        className="hx-field__input hx-field__area"
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
      />
      {error ? (
        <p id={`${areaId}-error`} className="hx-field__error">
          {error}
        </p>
      ) : hint ? (
        <p id={`${areaId}-hint`} className="hx-field__hint">
          {hint}
        </p>
      ) : null}
    </div>
  );
}
