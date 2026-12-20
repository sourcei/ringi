// The access token lives only in memory. The refresh token is an HttpOnly
// cookie scripts can't read, so a page
// script compromised by XSS can't steal a long-lived credential. localStorage
// holds only a non-secret hint that a session may exist, so anonymous visits
// don't start with a refresh call that is bound to fail.
const HINT_KEY = "ringi.signed_in";
const LEGACY_REFRESH_KEY = "ringi.refresh_token";

let accessToken: string | null = null;

function storage(): Storage | null {
  try {
    return localStorage;
  } catch {
    return null; // unavailable (private mode): sessions last until reload
  }
}

// Tokens stored by earlier versions are removed on load.
storage()?.removeItem(LEGACY_REFRESH_KEY);

export const tokenStore = {
  getAccess: () => accessToken,
  setAccess: (token: string | null) => {
    accessToken = token;
  },
  /** Whether a refresh cookie was set by an earlier sign-in. */
  hasSession: () => storage()?.getItem(HINT_KEY) === "1",
  setSignedIn(on: boolean) {
    if (on) storage()?.setItem(HINT_KEY, "1");
    else storage()?.removeItem(HINT_KEY);
  },
  clear() {
    accessToken = null;
    this.setSignedIn(false);
  },
};
