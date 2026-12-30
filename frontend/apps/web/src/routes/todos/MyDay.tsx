import { Alert, Button, TextField } from "@ringi/ui";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { problemMessage } from "../../api/errors";
import { TodoItem } from "./TodoItem";
import { useTodoActions, useTodoDay } from "./useTodos";

const SHOWN = 5;

/** Today's to-dos on Home: tick them off, add one, and see what's carried over. */
export function MyDay() {
  const { t } = useTranslation();
  const q = useTodoDay();
  const { create } = useTodoActions();
  const [title, setTitle] = useState("");
  const data = q.data;
  if (q.isError) {
    // People without an employee record have no to-dos; say nothing.
    return null;
  }
  if (!data) return null;
  const pending = [...data.carried_over.filter((x) => x.status === "overdue"), ...data.items.filter((x) => x.status !== "done")];
  const done = data.items.filter((x) => x.status === "done").length;
  const hidden = Math.max(0, pending.length - SHOWN) + data.carried_over.filter((x) => x.status !== "overdue").length;

  const add = (e: FormEvent) => {
    e.preventDefault();
    const v = title.trim();
    if (!v) return;
    create.mutate({ title: v, day: data.today }, { onSuccess: () => setTitle("") });
  };

  return (
    <section className="tile tile--myday" aria-labelledby="home-myday">
      <header className="tile__head">
        <h2 id="home-myday" className="tile__title">
          {t("home.myDayTitle")}
        </h2>
        {data.items.length > 0 && (
          <span className="tile__sub">{t("home.myDayProgress", { done, total: data.items.length })}</span>
        )}
      </header>
      {pending.length === 0 ? (
        <p className="tile__empty">{data.items.length > 0 ? t("home.myDayAllDone") : t("home.myDayEmpty")}</p>
      ) : (
        <ul className="todos todos--compact">
          {pending.slice(0, SHOWN).map((x) => (
            <TodoItem key={x.id} todo={x} today={data.today} compact />
          ))}
        </ul>
      )}
      <form className="myday__add" onSubmit={add}>
        <TextField label={t("home.myDayAdd")} value={title} maxLength={300} onChange={(e) => setTitle(e.target.value)} />
        <Button type="submit" variant="secondary" disabled={!title.trim() || create.isPending}>
          {t("todos.add")}
        </Button>
      </form>
      {create.isError && <Alert tone="error">{problemMessage(t, create.error)}</Alert>}
      <p className="tile__foot"><Link to="/todos">
        {hidden > 0 ? t("home.myDayMore", { count: hidden }) : t("home.myDayOpen")}</Link>
      </p>
    </section>
  );
}
