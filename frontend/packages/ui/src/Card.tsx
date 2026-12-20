import type { HTMLAttributes } from "react";

export type CardProps = HTMLAttributes<HTMLDivElement>;

export function Card({ className, ...rest }: CardProps) {
  return <div {...rest} className={["hx-card", className].filter(Boolean).join(" ")} />;
}
