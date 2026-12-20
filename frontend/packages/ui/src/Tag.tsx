import type { ReactNode } from "react";

export interface TagProps {
  tone?: "neutral" | "positive" | "warning" | "negative";
  children: ReactNode;
}

/** A short status label. Colour is never the only signal: the text says it. */
export function Tag({ tone = "neutral", children }: TagProps) {
  return <span className={`hx-tag hx-tag--${tone}`}>{children}</span>;
}
