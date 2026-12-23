/** Up to two initials: the first and last word of a name. */
function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  const first = Array.from(words[0] ?? "")[0] ?? "";
  const last = words.length > 1 ? (Array.from(words[words.length - 1] ?? "")[0] ?? "") : "";
  return (first + last).toLocaleUpperCase();
}

/**
 * A personal seal, as stamped on a ringi document: the person's initials in a
 * red ring. Used only where someone has signed off: an approved step, and the
 * moment of approving. It is decorative; the words beside it carry the
 * meaning, so it is hidden from assistive technology.
 * `stamp` plays a short stamping motion (skipped when reduced motion is set).
 */
export function Hanko({ name, size = "md", stamp = false }: { name: string; size?: "md" | "lg"; stamp?: boolean }) {
  return (
    <span className={["hanko", `hanko--${size}`, stamp ? "hanko--stamp" : ""].filter(Boolean).join(" ")} aria-hidden="true">
      <span className="hanko__text">{initials(name)}</span>
    </span>
  );
}
