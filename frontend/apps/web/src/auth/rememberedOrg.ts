/**
 * The organisation last signed in to on this device, so the sign-in page
 * needn't ask again. It holds only the public identifier and name.
 */
export interface RememberedOrg {
  slug: string;
  name: string;
}

const KEY = "ringi.organisation";

export function rememberedOrg(): RememberedOrg | null {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "null") as RememberedOrg | null;
    return v && typeof v.slug === "string" && typeof v.name === "string" ? v : null;
  } catch {
    return null;
  }
}

export function rememberOrg(org: RememberedOrg) {
  try {
    localStorage.setItem(KEY, JSON.stringify(org));
  } catch {
    // Private browsing or storage full: the page just asks next time.
  }
}

export function forgetOrg() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    // ignore
  }
}
