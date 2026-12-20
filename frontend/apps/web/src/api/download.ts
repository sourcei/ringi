import type { MouseEvent } from "react";

import { tokenStore } from "../auth/tokenStore";

/**
 * Click handler for links to authenticated downloads: fetches the file with
 * the in-memory access token and saves it, keeping the server's file name.
 */
export function downloadWithAuth(e: MouseEvent<HTMLAnchorElement>): void {
  e.preventDefault();
  const href = e.currentTarget.href;
  void (async () => {
    const res = await fetch(href, { headers: { Authorization: `Bearer ${tokenStore.getAccess() ?? ""}` } });
    if (!res.ok) return;
    const blob = await res.blob();
    const name = /filename="?([^";]+)"?/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? "attachment";
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
  })();
}
