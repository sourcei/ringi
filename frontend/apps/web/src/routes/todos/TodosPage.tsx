import { Alert, Button } from "@ringi/ui";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";

import { problemMessage } from "../../api/errors";
import { formatDate } from "../../i18n/format";
import { addDays } from "../timesheets/format";
import { TodoForm, TodoItem } from "./TodoItem";
import { fieldsOf, useTodoActions, useTodoDay, type Todo } from "./useTodos";

/** Planned, overdue first, then the caller's order. */
function ordered(items: Todo[]): Todo[] {
  return [...items].sort((a, b) => Number(b.status === "overdue") - Number(a.status === "overdue"));
}

/** The caller's to-dos, one day at a time, with unfinished ones carried into today. */
export function TodosPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const asked = params.get("day") ?? undefined;
  const q = useTodoDay(asked);
  const { create, update, reorder } = useTodoActions();
  const data = q.data;
  const day = data?.day ?? asked;
  const today = data?.today;
  const go = (d: string) => setParams(d === today ? {} : { day: d });

  const items = data ? ordered(data.items) : [];
  const move = (i: number, by: number) => {
    if (!data) return;
    const ids = items.map((x) => x.id);
    const j = i + by;
    if (j < 0 || j >= ids.length) return;
    const [x, y] = [ids[i], ids[j]];
    if (!x || !y) return;
    ids[i] = y;
    ids[j] = x;
    reorder.mutate({ day: data.day, ids });
  };
  const open = items.filter((x) => x.status !== "done").length;

  return (
    <section aria-labelledby="todos-title">
      <h1 id="todos-title" className="page-title">
        {t("todos.title")}
      </h1>
      <p className="lede">{t("todos.lede")}</p>
      {day && (
        <div className="month-nav">
          <Button variant="ghost" onClick={() => go(addDays(day, -1))} aria-label={t("todos.prevDay")}>
            ←
          </Button>
          <h2 className="month-nav__title" aria-live="polite">
            {day === today ? t("todos.today", { date: formatDate(day) }) : formatDate(day)}
          </h2>
          <Button variant="ghost" onClick={() => go(addDays(day, 1))} aria-label={t("todos.nextDay")}>
            →
          </Button>
          {today && day !== today && (
            <Button variant="secondary" onClick={() => go(today)}>
              {t("todos.backToToday")}
            </Button>
          )}
        </div>
      )}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {data && today && (
        <>
          <TodoForm
            key={`${data.day}-${create.submittedAt}`}
            initial={{ title: "", day: data.day }}
            submitLabel={t("todos.add")}
            busy={create.isPending}
            error={create.error}
            onSubmit={(f) => create.mutate(f)}
          />
          {reorder.isError && <Alert tone="error">{problemMessage(t, reorder.error)}</Alert>}
          {items.length === 0 ? (
            <p className="empty">{day === today ? t("todos.emptyToday") : t("todos.emptyDay")}</p>
          ) : (
            <>
              <p className="muted" aria-live="polite">
                {t("todos.openCount", { count: open })}
              </p>
              <ul className="todos" aria-label={t("todos.listLabel")}>
                {items.map((x, i) => (
                  <TodoItem
                    key={x.id}
                    todo={x}
                    today={today}
                    onMoveUp={i > 0 ? () => move(i, -1) : undefined}
                    onMoveDown={i < items.length - 1 ? () => move(i, 1) : undefined}
                  />
                ))}
              </ul>
            </>
          )}
          {data.carried_over.length > 0 && (
            <section className="todos-carried" aria-labelledby="todos-carried">
              <h2 id="todos-carried" className="section-title">
                {t("todos.carriedTitle", { count: data.carried_over.length })}
              </h2>
              <p className="muted">{t("todos.carriedHint")}</p>
              <ul className="todos">
                {ordered(data.carried_over).map((x) => (
                  <TodoItem
                    key={x.id}
                    todo={x}
                    today={today}
                    onMoveToToday={() => update.mutate({ id: x.id, body: { ...fieldsOf(x), day: today, done: false } })}
                  />
                ))}
              </ul>
            </section>
          )}
          <p className="muted">
            <Link to="/timesheets">{t("todos.toTimesheet")}</Link>
          </p>
        </>
      )}
    </section>
  );
}
