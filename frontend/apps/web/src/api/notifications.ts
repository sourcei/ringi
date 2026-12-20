import { useQuery } from "@tanstack/react-query";

import { api } from "./client";
import { unwrap } from "./query";

/** Unread count for the header, refreshed every minute. */
export function useUnreadCount(): number {
  const q = useQuery({
    queryKey: ["notifications", "unread"],
    queryFn: () => unwrap(api.GET("/notifications", { params: { query: { limit: 1, unread_only: true } } })),
    refetchInterval: 60_000,
  });
  return q.data?.unread_count ?? 0;
}
