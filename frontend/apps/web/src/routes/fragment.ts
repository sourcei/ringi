/** Reads a value from the URL fragment, which browsers never send to servers. */
export function fragmentParam(hash: string, key: string): string {
  return new URLSearchParams(hash.replace(/^#/, "")).get(key) ?? "";
}
