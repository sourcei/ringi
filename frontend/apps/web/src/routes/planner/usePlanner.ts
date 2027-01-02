import type { Schemas } from "@ringi/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "../../api/client";
import { idempotencyKey, unwrap } from "../../api/query";

export type Board = Schemas["Board"];
export type Issue = Schemas["Issue"];
export type Column = Schemas["BoardColumn"];
export type IssueUpdate = Schemas["IssueUpdate"];

export const TYPES = ["task", "bug", "story"] as const;
export const PRIORITIES = ["urgent", "high", "medium", "low"] as const;

export const boardKey = (projectId: string) => ["board", projectId] as const;

export function useBoard(projectId: string) {
  return useQuery({
    queryKey: boardKey(projectId),
    queryFn: () => unwrap(api.GET("/projects/{id}/board", { params: { path: { id: projectId } } })),
  });
}

/** The board with an issue put in a column, above beforeId or at the end. */
export function withMove(board: Board, id: string, columnId: string, beforeId?: string): Board {
  const issue = board.issues.find((i) => i.id === id);
  if (!issue) return board;
  const rest = board.issues.filter((i) => i.id !== id);
  const at = beforeId ? rest.findIndex((i) => i.id === beforeId) : -1;
  const moved = { ...issue, column_id: columnId };
  return { ...board, issues: at < 0 ? [...rest, moved] : [...rest.slice(0, at), moved, ...rest.slice(at)] };
}

export interface Move {
  id: string;
  columnId: string;
  beforeId?: string;
}

/** Moves issues on the board at once, and puts them back if the server refuses. */
export function useMoveIssue(projectId: string) {
  const qc = useQueryClient();
  const key = boardKey(projectId);
  const mutationKey = ["move", projectId];
  return useMutation({
    mutationKey,
    // One at a time and in order, so quick repeated moves can't overtake each other.
    scope: { id: `move-${projectId}` },
    mutationFn: (m: Move) =>
      unwrap(
        api.POST("/issues/{id}/move", {
          params: { path: { id: m.id }, header: { "Idempotency-Key": idempotencyKey() } },
          body: { column_id: m.columnId, before_id: m.beforeId },
        }),
      ),
    onMutate: async (m) => {
      await qc.cancelQueries({ queryKey: key });
      qc.setQueryData<Board>(key, (b) => b && withMove(b, m.id, m.columnId, m.beforeId));
    },
    onSettled: (_d, _e, m) => {
      void qc.invalidateQueries({ queryKey: ["issues", projectId] });
      void qc.invalidateQueries({ queryKey: ["issue", m.id] });
      // Reload only after the last queued move, or the board would jump back.
      if (qc.isMutating({ mutationKey }) === 1) void qc.invalidateQueries({ queryKey: key });
    },
  });
}

/** Creates, changes and deletes issues, refreshing what shows them. */
export function useIssueActions(projectId: string) {
  const qc = useQueryClient();
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: boardKey(projectId) });
    void qc.invalidateQueries({ queryKey: ["issues", projectId] });
  };
  const create = useMutation({
    mutationFn: (body: Schemas["IssueInput"]) =>
      unwrap(api.POST("/projects/{id}/issues", { params: { path: { id: projectId }, header: { "Idempotency-Key": idempotencyKey() } }, body })),
    onSuccess: refresh,
  });
  const update = useMutation({
    mutationFn: ({ id, body }: { id: string; body: IssueUpdate }) => unwrap(api.PUT("/issues/{id}", { params: { path: { id } }, body })),
    onSuccess: (issue) => {
      qc.setQueryData(["issue", issue.id], issue);
      refresh();
    },
  });
  const remove = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/issues/{id}", { params: { path: { id } } })),
    onSuccess: refresh,
  });
  return { create, update, remove };
}
