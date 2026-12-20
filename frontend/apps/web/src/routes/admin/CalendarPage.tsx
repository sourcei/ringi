import type { Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { formatLocale } from "../../i18n/formatLocale";

type Holiday = Schemas["Holiday"];
const isLeap = (y: number) => y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0);
type HolidayForm = { date: string; name: string; optional: boolean; recurring: boolean; regions: string };
const BLANK: HolidayForm = { date: "", name: "", optional: false, recurring: false, regions: "" };

const toBody = (f: HolidayForm) => ({
  date: f.date,
  name: f.name,
  optional: f.optional,
  recurring: f.recurring,
  regions: f.regions.split(",").map((r) => r.trim()).filter(Boolean),
});

const toForm = (h: Holiday): HolidayForm => ({
  date: h.date,
  name: h.name,
  optional: h.optional,
  recurring: h.recurring ?? false,
  regions: (h.regions ?? []).join(", "),
});

export function CalendarPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const qc = useQueryClient();
  const [year, setYear] = useState(() => new Date().getFullYear());
  const [form, setForm] = useState<HolidayForm>(BLANK);
  // The holiday being changed, if any; the form below edits it in place of adding.
  const [editing, setEditing] = useState<Holiday | null>(null);
  const cal = useQuery({ queryKey: ["holiday-calendar", id], queryFn: () => unwrap(api.GET("/holiday-calendars/{id}", { params: { path: { id } } })) });
  const key = ["holidays", id, year];
  const holidays = useQuery({
    queryKey: key,
    queryFn: () => unwrap(api.GET("/holiday-calendars/{id}/holidays", { params: { path: { id }, query: { year } } })),
  });
  const add = useMutation({
    mutationFn: () =>
      editing
        ? unwrap(api.PUT("/holiday-calendars/{id}/holidays/{holidayId}", { params: { path: { id, holidayId: editing.id } }, body: toBody(form) }))
        : unwrap(
            api.POST("/holiday-calendars/{id}/holidays", {
              params: { path: { id }, header: { "Idempotency-Key": idempotencyKey() } },
              body: toBody(form),
            }),
          ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["holidays", id] });
      setForm(BLANK);
      setEditing(null);
    },
  });
  const startEdit = (h: Holiday) => {
    add.reset();
    setEditing(h);
    setForm(toForm(h));
    document.getElementById("holiday-form")?.scrollIntoView?.({ block: "start" });
  };
  const remove = useMutation({
    mutationFn: (holidayId: string) => unwrap(api.DELETE("/holiday-calendars/{id}/holidays/{holidayId}", { params: { path: { id, holidayId } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["holidays", id] }),
  });
  const errs = fieldErrors(t, add.error);

  return (
    <section aria-labelledby="cal-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="cal-title" className="page-title">
        {cal.data?.name ?? t("org.holidays")}
      </h1>
      {cal.data && <WeeklyOff calendar={cal.data} />}
      <div className="year-switch" role="group" aria-label={t("org.year")}>
        <Button variant="secondary" onClick={() => setYear((y) => y - 1)} aria-label={t("org.previousYear")}>
          {year - 1}
        </Button>
        <span className="year-switch__current" aria-live="polite">
          {year}
        </span>
        <Button variant="secondary" onClick={() => setYear((y) => y + 1)} aria-label={t("org.nextYear")}>
          {year + 1}
        </Button>
      </div>

      {holidays.isError && <Alert tone="error">{problemMessage(t, holidays.error)}</Alert>}
      {holidays.data && holidays.data.items.length === 0 && <p className="empty">{t("org.noHolidays", { year })}</p>}
      {holidays.data && holidays.data.items.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table">
            <thead>
              <tr>
                <th scope="col">{t("org.date")}</th>
                <th scope="col">{t("org.name")}</th>
                <th scope="col">{t("org.region")}</th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {holidays.data.items.map((h) => (
                <tr key={h.id}>
                  <td>
                    {formatDate(h.recurring && Number(h.date.slice(0, 4)) <= year && (h.date.slice(5) !== "02-29" || isLeap(year)) ? `${year}${h.date.slice(4)}` : h.date)}
                    {h.recurring && <p className="muted holiday-row__note">{t("org.recurringFrom", { year: h.date.slice(0, 4) })}</p>}
                  </td>
                  <td>
                    {h.name} {h.optional && <Tag>{t("org.optional")}</Tag>} {h.recurring && <Tag>{t("org.recurring")}</Tag>}
                  </td>
                  <td>{h.regions?.length ? h.regions.join(", ") : <span className="muted">{t("org.everywhere")}</span>}</td>
                  <td className="row-actions">
                    <Button variant="ghost" aria-label={t("org.editHoliday", { name: h.name })} onClick={() => startEdit(h)}>
                      {t("common.edit")}
                    </Button>
                    <Button variant="ghost" aria-label={t("common.removeNamed", { name: h.name })} onClick={() => remove.mutate(h.id)}>
                      {t("common.remove")}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h2 className="section-title" id="holiday-form">
        {editing ? t("org.editHoliday", { name: editing.name }) : t("org.addHoliday")}
      </h2>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          add.mutate();
        }}
      >
        <div className="form__grid">
          <TextField label={form.recurring ? t("org.dateYearly") : t("org.date")} type="date" required value={form.date}
            onChange={(e) => setForm({ ...form, date: e.target.value })} error={errs.date} />
          <TextField label={t("org.name")} required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} error={errs.name} />
          <TextField label={t("org.regions")} hint={t("org.regionsHint")} value={form.regions}
            onChange={(e) => setForm({ ...form, regions: e.target.value })} error={errs.regions} />
        </div>
        <CheckboxField label={t("org.recurringHint")} checked={form.recurring} onChange={(e) => setForm({ ...form, recurring: e.target.checked })} />
        <CheckboxField label={t("org.optionalHint")} checked={form.optional} onChange={(e) => setForm({ ...form, optional: e.target.checked })} />
        {add.isError && <Alert tone="error">{problemMessage(t, add.error)}</Alert>}
        <div className="form__actions">
          <Button type="submit" busy={add.isPending}>
            {editing ? t("org.saveHoliday") : t("common.add")}
          </Button>
          {editing && (
            <Button
              variant="ghost"
              onClick={() => {
                setEditing(null);
                setForm(BLANK);
                add.reset();
              }}
            >
              {t("common.cancel")}
            </Button>
          )}
        </div>
      </form>
    </section>
  );
}

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;

/** Which weekdays are not worked; leave skips them when counting days. */
function WeeklyOff({ calendar }: { calendar: Schemas["HolidayCalendar"] }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: (days: number[]) =>
      unwrap(
        api.PUT("/holiday-calendars/{id}", {
          params: { path: { id: calendar.id } },
          body: { name: calendar.name, country_code: calendar.country_code, weekly_off_days: days },
        }),
      ),
    onSuccess: (d) => qc.setQueryData(["holiday-calendar", calendar.id], d),
  });
  const off = calendar.weekly_off_days ?? [6, 7];
  const label = (d: number) => new Intl.DateTimeFormat(formatLocale(), { weekday: "long", timeZone: "UTC" }).format(new Date(Date.UTC(2024, 0, d)));
  return (
    <fieldset className="form__section weekly-off">
      <legend>{t("org.weeklyOff")}</legend>
      <p className="muted">{t("org.weeklyOffHint")}</p>
      <div className="weekly-off__days">
        {WEEKDAYS.map((d) => (
          <CheckboxField
            key={d}
            label={label(d)}
            checked={off.includes(d)}
            disabled={save.isPending || (!off.includes(d) && off.length >= 6)}
            onChange={(e) => save.mutate(e.target.checked ? [...off, d].sort() : off.filter((x) => x !== d))}
          />
        ))}
      </div>
      {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
    </fieldset>
  );
}
