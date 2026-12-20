import type { ReactNode } from "react";

export interface AlertProps {
  tone?: "error" | "info" | "success";
  children: ReactNode;
}

export function Alert({ tone = "info", children }: AlertProps) {
  return (
    <div className={`hx-alert hx-alert--${tone}`} role={tone === "error" ? "alert" : "status"}>
      {children}
    </div>
  );
}
