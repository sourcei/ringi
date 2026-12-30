import type { Schemas } from "@ringi/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "../../api/client";
import { idempotencyKey, unwrap } from "../../api/query";

export type Todo = Schemas["Todo"];
export type TodoDay = Schemas["TodoDay"];

/** The caller's to-dos for a day; undefined means today. */
export function useTodoDay(day?: string) {
  return useQuery({
    queryKey: ["todos", day ?? "today"],
    queryFn: () => unwrap(api.GET("/me/todos", { params: { query: day ? { day } : {} } })),
  });
}

/** Fields of a to-do that its forms edit. */
export interface TodoFields {
  title: string;
  note?: string;
  day: string;
  due_date?: string;
  estimate_minutes?: number;
  project_id?: string;
  task_id?: string;
}

export function fieldsOf(t: Todo): TodoFields {
  return {
    title: t.title,
    note: t.note,
    day: t.day,
    due_date: t.due_date,
    estimate_minutes: t.estimate_minutes,
    project_id: t.project_id,
    task_id: t.task_id,
  };
}

/** Every to-do mutation refreshes all cached days and, after logging, the timesheets. */
export function useTodoActions() {
  const qc = useQueryClient();
  const done = () => void qc.invalidateQueries({ queryKey: ["todos"] });
  const create = useMutation({
    mutationFn: (body: TodoFields) => unwrap(api.POST("/me/todos", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body })),
    onSuccess: done,
  });
  const update = useMutation({
    mutationFn: ({ id, body }: { id: string; body: TodoFields & { done: boolean } }) =>
      unwrap(api.PUT("/me/todos/{id}", { params: { path: { id } }, body })),
    onSuccess: done,
  });
  const remove = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/me/todos/{id}", { params: { path: { id } } })),
    onSuccess: done,
  });
  const reorder = useMutation({
    mutationFn: (body: { day: string; ids: string[] }) => unwrap(api.PUT("/me/todos/order", { body })),
    onSettled: done,
  });
  const log = useMutation({
    mutationFn: ({ id, body }: { id: string; body: { minutes: number; task_id?: string; date?: string } }) =>
      unwrap(api.POST("/me/todos/{id}/log", { params: { path: { id }, header: { "Idempotency-Key": idempotencyKey() } }, body })),
    onSuccess: () => {
      done();
      void qc.invalidateQueries({ queryKey: ["timesheets"] });
    },
  });
  return { create, update, remove, reorder, log };
}

/** The caller's projects, for linking to-dos and picking a task to log to. */
export function useMyProjects() {
  return useQuery({ queryKey: ["me", "projects"], queryFn: () => unwrap(api.GET("/me/projects")) });
}
