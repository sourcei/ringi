import { Alert, Button, SelectField, TextField } from "@ringi/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { boardKey, useBoard, type Board, type Column } from "./usePlanner";

const CATEGORIES = ["todo", "in_progress", "done"] as const;

interface Draft {
  key: string;
  id?: string;
  name: string;
  category: Column["category"];
}

const drafts = (b: Board): Draft[] => b.columns.map((c) => ({ key: c.id, id: c.id, name: c.name, category: c.category }));

/** Lets leads rename, reorder, add and remove the board's columns. */
export function ColumnsEditor({ projectId }: { projectId: string }) {
  const board = useBoard(projectId);
  return board.data ? <Editor board={board.data} /> : null;
}

function Editor({ board }: { board: Board }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [cols, setCols] = useState(() => drafts(board));
  const added = useRef(0);
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/projects/{id}/columns", {
          params: { path: { id: board.project.id } },
          body: { columns: cols.map(({ id, name, category }) => ({ id, name: name.trim(), category })) },
        }),
      ),
    onSuccess: (b) => {
      qc.setQueryData(boardKey(board.project.id), b);
      setCols(drafts(b));
    },
  });
  const change = (next: Draft[]) => {
    save.reset();
    setCols(next);
  };
  const patch = (i: number, p: Partial<Draft>) => change(cols.map((c, j) => (j === i ? { ...c, ...p } : c)));
  const swap = (i: number) => {
    const [a, b] = [cols[i], cols[i + 1]];
    if (a && b) change([...cols.slice(0, i), b, a, ...cols.slice(i + 2)]);
  };
  const errs = fieldErrors(t, save.error);
  return (
    <section aria-labelledby="columns-title" className="panel">
      <h2 id="columns-title" className="section-title">
        {t("planner.columns")}
      </h2>
      <p className="muted">{t("planner.columnsHint")}</p>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <ol className="columns-edit">
          {cols.map((c, i) => {
            const name = c.name || t("planner.columnN", { n: i + 1 });
            return (
              <li key={c.key}>
                <TextField label={t("planner.columnName")} value={c.name} maxLength={50} onChange={(e) => patch(i, { name: e.target.value })} error={errs[`columns.${i}.name`]} />
                <SelectField
                  label={t("planner.category")}
                  value={c.category}
                  onChange={(e) => patch(i, { category: e.target.value as Column["category"] })}
                  options={CATEGORIES.map((x) => ({ value: x, label: t(`planner.categories.${x}`) }))}
                />
                <span className="columns-edit__actions">
                  <Button type="button" variant="ghost" disabled={i === 0} onClick={() => swap(i - 1)} aria-label={t("planner.columnUp", { name })}>
                    ↑
                  </Button>
                  <Button type="button" variant="ghost" disabled={i === cols.length - 1} onClick={() => swap(i)} aria-label={t("planner.columnDown", { name })}>
                    ↓
                  </Button>
                  <Button type="button" variant="ghost" disabled={cols.length <= 2} onClick={() => change(cols.filter((_, j) => j !== i))} aria-label={t("common.removeNamed", { name })}>
                    {t("common.remove")}
                  </Button>
                </span>
              </li>
            );
          })}
        </ol>
        {errs.columns && <Alert tone="error">{errs.columns}</Alert>}
        {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
        {save.isSuccess && <Alert tone="success">{t("common.saved")}</Alert>}
        <div className="form__actions">
          <Button type="submit" busy={save.isPending}>
            {t("planner.saveColumns")}
          </Button>
          {cols.length < 12 && (
            <Button type="button" variant="secondary" onClick={() => change([...cols, { key: `new-${++added.current}`, name: "", category: "in_progress" }])}>
              {t("planner.addColumn")}
            </Button>
          )}
        </div>
      </form>
    </section>
  );
}
