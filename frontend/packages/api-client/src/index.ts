// Typed client for the Ringi API. Types in schema.gen.ts are generated from
// backend/api/openapi.yaml by `make gen` — never edit them by hand.
import createClient, { type Middleware } from "openapi-fetch";

import type { components, paths } from "./schema.gen";

export type { components, paths };
export type Schemas = components["schemas"];
export type Problem = Schemas["Problem"];
export type Role = Schemas["Role"];
export type Session = Schemas["Session"];
export type TokenPair = Schemas["TokenPair"];

export type RingiClient = ReturnType<typeof createClient<paths>>;

export interface ClientOptions {
  baseUrl?: string;
  /** Returns the current access token, if any. */
  getAccessToken?: () => string | null;
  /**
   * Called once when a request fails with 401. Resolve true after obtaining a
   * new access token to retry the request, false to give up.
   */
  onUnauthorized?: () => Promise<boolean>;
  fetch?: typeof globalThis.fetch;
}

const PUBLIC_PATHS = ["/auth/login", "/auth/refresh", "/auth/logout", "/auth/register"];

export function createRingiClient(opts: ClientOptions = {}): RingiClient {
  const baseUrl = opts.baseUrl ?? "/api/v1";
  // Resolve fetch lazily so tests (and polyfills) can replace it after import.
  const doFetch = opts.fetch ?? ((input: Request) => globalThis.fetch(input));
  const client = createClient<paths>({ baseUrl, fetch: doFetch });

  // Clones of outgoing requests, kept so a request can be retried once after a
  // token refresh (a Request body can only be read once).
  const requestCopies = new WeakMap<Request, Request>();
  const auth: Middleware = {
    onRequest({ request, schemaPath }) {
      const token = opts.getAccessToken?.();
      if (token && !PUBLIC_PATHS.includes(schemaPath)) {
        request.headers.set("Authorization", `Bearer ${token}`);
      }
      requestCopies.set(request, request.clone());
      return request;
    },
    async onResponse({ request, response, schemaPath }) {
      if (response.status !== 401 || PUBLIC_PATHS.includes(schemaPath) || !opts.onUnauthorized) {
        return response;
      }
      const copy = requestCopies.get(request);
      if (!copy || !(await opts.onUnauthorized())) {
        return response;
      }
      const token = opts.getAccessToken?.();
      if (token) copy.headers.set("Authorization", `Bearer ${token}`);
      return doFetch(copy);
    },
  };
  client.use(auth);
  return client;
}

/** Narrows an unknown error body to an RFC 9457 problem. */
export function isProblem(value: unknown): value is Problem {
  return typeof value === "object" && value !== null && "status" in value && "title" in value;
}
