import type { Schemas } from "@ringi/api-client";
import { useQuery } from "@tanstack/react-query";

import { api } from "./client";

/** Unwraps an openapi-fetch result, throwing the problem body on error. */
export async function unwrap<T>(p: Promise<{ data?: T; error?: unknown }>): Promise<T> {
  const { data, error } = await p;
  if (error !== undefined) throw error;
  return data as T;
}

/** A fresh Idempotency-Key for one user action (rule 10). */
export function idempotencyKey(): string {
  return crypto.randomUUID();
}

export type Company = Schemas["Company"];
export type Branch = Schemas["Branch"];
export type Department = Schemas["Department"];
export type Designation = Schemas["Designation"];
export type HolidayCalendar = Schemas["HolidayCalendar"];
export type Employee = Schemas["Employee"];

const ORG_LIMIT = 200;

/** Active organisation structure, for pickers and name lookups. */
export function useOrgLists() {
  const companies = useQuery({
    queryKey: ["companies"],
    queryFn: () => unwrap(api.GET("/companies", { params: { query: { limit: ORG_LIMIT } } })),
  });
  const branches = useQuery({
    queryKey: ["branches"],
    queryFn: () => unwrap(api.GET("/branches", { params: { query: { limit: ORG_LIMIT } } })),
  });
  const departments = useQuery({
    queryKey: ["departments"],
    queryFn: () => unwrap(api.GET("/departments", { params: { query: { limit: ORG_LIMIT } } })),
  });
  const designations = useQuery({
    queryKey: ["designations"],
    queryFn: () => unwrap(api.GET("/designations", { params: { query: { limit: ORG_LIMIT } } })),
  });
  const calendars = useQuery({
    queryKey: ["holiday-calendars"],
    queryFn: () => unwrap(api.GET("/holiday-calendars", { params: { query: { limit: ORG_LIMIT } } })),
  });
  return {
    companies: companies.data?.items ?? [],
    branches: branches.data?.items ?? [],
    departments: departments.data?.items ?? [],
    designations: designations.data?.items ?? [],
    calendars: calendars.data?.items ?? [],
    loading: companies.isPending || branches.isPending || departments.isPending || designations.isPending,
  };
}

/** Empty strings become undefined so optional fields are omitted. */
export function blankToUndefined<T extends Record<string, unknown>>(obj: T): T {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(obj)) {
    out[k] = v === "" ? undefined : v;
  }
  return out as T;
}
