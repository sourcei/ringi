import type { Schemas } from "@ringi/api-client";
import { useQuery } from "@tanstack/react-query";

import { api } from "../api/client";
import { unwrap } from "../api/query";

export type HolidayDay = Schemas["HolidayOccurrence"];

/** Holidays that apply to the signed-in employee in [from, to], by date. */
export function useMyHolidays(from: string, to: string) {
  const q = useQuery({
    queryKey: ["holidays", "mine", from, to],
    queryFn: () => unwrap(api.GET("/me/holidays", { params: { query: { from, to } } })),
    staleTime: 10 * 60_000,
  });
  const byDate = new Map((q.data?.items ?? []).map((h) => [h.date, h]));
  return { ...q, byDate };
}
