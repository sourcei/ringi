import { useId, type InputHTMLAttributes } from "react";

export interface CheckboxFieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "type"> {
  label: string;
}

export function CheckboxField({ label, id, className, ...rest }: CheckboxFieldProps) {
  const generated = useId();
  const boxId = id ?? generated;
  return (
    <div className={["hx-check", className].filter(Boolean).join(" ")}>
      <input {...rest} id={boxId} type="checkbox" className="hx-check__box" />
      <label htmlFor={boxId}>{label}</label>
    </div>
  );
}
