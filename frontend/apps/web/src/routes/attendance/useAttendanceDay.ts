import { useQuery } from "@tanstack/react-query";

import { api } from "../../api/client";
import { unwrap } from "../../api/query";

/** The query for one person's day, shared by the team panel and the employee's own day. */
export function useAttendanceDay(employeeId: string | undefined, date: string) {
  return useQuery({
    queryKey: ["attendance", "day", employeeId, date],
    enabled: Boolean(employeeId),
    queryFn: () => unwrap(api.GET("/employees/{id}/attendance/{date}", { params: { path: { id: employeeId ?? "", date } } })),
  });
}
