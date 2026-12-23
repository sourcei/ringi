import type { Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, SelectField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { todayISO } from "../leave/format";

type Shift = Schemas["ShiftType"];

export function ShiftsPage() {
  const { t } = useTranslation();
  return (
    <section aria-labelledby="shifts-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="shifts-title" className="page-title">
        {t("shifts.title")}
      </h1>
      <p className="lede">{t("shifts.lede")}</p>
      <ShiftTypes />
      <Roster />
    </section>
  );
}

function ShiftTypes() {
  const { t } = useTranslation();
  const shifts = useQuery({ queryKey: ["shift-types"], queryFn: () => unwrap(api.GET("/shift-types")) });
  const [editing, setEditing] = useState<Shift | "new" | null>(null);
  return (
    <section aria-labelledby="st-title" className="panel">
      <div className="page-head">
        <h2 id="st-title" className="section-title">
          {t("shifts.types")}
        </h2>
        {editing === null && (
          <Button variant="secondary" onClick={() => setEditing("new")}>
            {t("shifts.add")}
          </Button>
        )}
      </div>
      {editing !== null && <ShiftForm shift={editing === "new" ? undefined : editing} onDone={() => setEditing(null)} />}
      {shifts.isError && <Alert tone="error">{problemMessage(t, shifts.error)}</Alert>}
      <div className="hx-table-wrap">
        <table className="hx-table hx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t("org.name")}</th>
              <th scope="col">{t("shifts.hours")}</th>
              <th scope="col">{t("shifts.rules")}</th>
              <th scope="col">
                <span className="hx-visually-hidden">{t("common.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shifts.data?.items.map((s) => (
              <tr key={s.id}>
                <td>
                  {s.name} {s.is_default && <Tag tone="positive">{t("shifts.default")}</Tag>}
                </td>
                <td className="num">
                  {s.start_time}–{s.end_time}
                  {s.overnight && <span className="muted"> {t("attendance.overnight")}</span>}
                </td>
                <td className="muted">
                  {t("shifts.rulesSummary", { grace: s.grace_minutes, half: s.half_day_minutes, absent: s.absent_minutes })}
                </td>
                <td className="row-actions">
                  <Button variant="ghost" onClick={() => setEditing(s)}>
                    {t("common.editNamed", { name: s.name })}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function ShiftForm({ shift, onDone }: { shift?: Shift; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [v, setV] = useState({
    name: shift?.name ?? "",
    start_time: shift?.start_time ?? "09:00",
    end_time: shift?.end_time ?? "18:00",
    grace_minutes: String(shift?.grace_minutes ?? 15),
    half_day_minutes: String(shift?.half_day_minutes ?? 270),
    absent_minutes: String(shift?.absent_minutes ?? 60),
    is_default: shift?.is_default ?? false,
  });
  const save = useMutation({
    mutationFn: () => {
      const body = {
        name: v.name.trim(),
        start_time: v.start_time,
        end_time: v.end_time,
        grace_minutes: Number(v.grace_minutes) || 0,
        half_day_minutes: Number(v.half_day_minutes) || 0,
        absent_minutes: Number(v.absent_minutes) || 0,
        is_default: v.is_default,
      };
      return unwrap(
        shift
          ? api.PUT("/shift-types/{id}", { params: { path: { id: shift.id } }, body })
          : api.POST("/shift-types", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body }),
      );
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["shift-types"] });
      onDone();
    },
  });
  const archive = useMutation({
    mutationFn: () => unwrap(api.DELETE("/shift-types/{id}", { params: { path: { id: shift!.id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["shift-types"] });
      onDone();
    },
  });
  const errs = fieldErrors(t, save.error);
  const overnight = v.end_time <= v.start_time;
  return (
    <form
      className="org-form"
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <div className="form__grid">
        <TextField label={t("org.name")} value={v.name} maxLength={100} onChange={(e) => setV({ ...v, name: e.target.value })} error={errs.name} />
        <span />
        <TextField label={t("shifts.start")} type="time" value={v.start_time} onChange={(e) => setV({ ...v, start_time: e.target.value })} error={errs.start_time} />
        <TextField
          label={t("shifts.end")}
          type="time"
          hint={overnight ? t("shifts.endsNextDay") : undefined}
          value={v.end_time}
          onChange={(e) => setV({ ...v, end_time: e.target.value })}
          error={errs.end_time}
        />
        <TextField label={t("shifts.grace")} hint={t("shifts.graceHint")} type="number" min={0} max={240} value={v.grace_minutes} onChange={(e) => setV({ ...v, grace_minutes: e.target.value })} />
        <TextField
          label={t("shifts.halfDay")}
          hint={t("shifts.halfDayHint")}
          type="number"
          min={0}
          value={v.half_day_minutes}
          onChange={(e) => setV({ ...v, half_day_minutes: e.target.value })}
          error={errs.half_day_minutes}
        />
        <TextField
          label={t("shifts.absent")}
          hint={t("shifts.absentHint")}
          type="number"
          min={0}
          value={v.absent_minutes}
          onChange={(e) => setV({ ...v, absent_minutes: e.target.value })}
          error={errs.absent_minutes}
        />
      </div>
      <CheckboxField label={t("shifts.makeDefault")} checked={v.is_default} onChange={(e) => setV({ ...v, is_default: e.target.checked })} />
      {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      {archive.isError && <Alert tone="error">{problemMessage(t, archive.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending}>
          {t("common.save")}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t("common.cancel")}
        </Button>
        {shift && !shift.is_default && (
          <Button type="button" variant="danger" busy={archive.isPending} onClick={() => archive.mutate()}>
            {t("common.archiveNamed", { name: shift.name })}
          </Button>
        )}
      </div>
    </form>
  );
}

function Roster() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const shifts = useQuery({ queryKey: ["shift-types"], queryFn: () => unwrap(api.GET("/shift-types")) });
  const people = useQuery({
    queryKey: ["employees", "picker"],
    queryFn: () => unwrap(api.GET("/employees", { params: { query: { limit: 200, status: "active" } } })),
  });
  const assignments = useQuery({
    queryKey: ["shift-assignments"],
    queryFn: () => unwrap(api.GET("/shift-assignments", { params: { query: { limit: 100 } } })),
  });
  const [form, setForm] = useState({ shift_type_id: "", effective_from: todayISO(), effective_to: "" });
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("");
  const assign = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/shift-assignments", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body: { employee_ids: [...chosen], shift_type_id: form.shift_type_id, effective_from: form.effective_from, effective_to: form.effective_to || undefined },
        }),
      ),
    onSuccess: () => {
      setChosen(new Set());
      void qc.invalidateQueries({ queryKey: ["shift-assignments"] });
    },
  });
  const remove = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/shift-assignments/{id}", { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["shift-assignments"] }),
  });
  const errs = fieldErrors(t, assign.error);
  const visible = (people.data?.items ?? []).filter((p) => p.full_name.toLowerCase().includes(filter.trim().toLowerCase()));
  const toggle = (id: string, on: boolean) =>
    setChosen((cur) => {
      const next = new Set(cur);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const def = shifts.data?.items.find((s) => s.is_default);
  return (
    <section aria-labelledby="roster-title" className="panel">
      <h2 id="roster-title" className="section-title">
        {t("shifts.roster")}
      </h2>
      <p className="muted">{def ? t("shifts.rosterLede", { name: def.name }) : t("shifts.rosterNoDefault")}</p>
      <form
        className="org-form"
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          assign.mutate();
        }}
      >
        <div className="form__grid">
          <SelectField
            label={t("shifts.shift")}
            value={form.shift_type_id}
            onChange={(e) => setForm({ ...form, shift_type_id: e.target.value })}
            options={[{ value: "", label: t("approvals.choosePerson") }, ...(shifts.data?.items ?? []).map((s) => ({ value: s.id, label: `${s.name} (${s.start_time}–${s.end_time})` }))]}
            error={errs.shift_type_id}
          />
          <span />
          <TextField label={t("leaveSetup.effectiveFrom")} type="date" value={form.effective_from} onChange={(e) => setForm({ ...form, effective_from: e.target.value })} error={errs.effective_from} />
          <TextField
            label={t("shifts.until")}
            hint={t("shifts.untilHint")}
            type="date"
            min={form.effective_from}
            value={form.effective_to}
            onChange={(e) => setForm({ ...form, effective_to: e.target.value })}
            error={errs.effective_to}
          />
        </div>
        <fieldset className="form__section people-pick">
          <legend>{t("shifts.who", { count: chosen.size })}</legend>
          <TextField label={t("people.search")} value={filter} onChange={(e) => setFilter(e.target.value)} />
          <div className="people-pick__list">
            {visible.map((p) => (
              <CheckboxField key={p.id} label={p.full_name} checked={chosen.has(p.id)} onChange={(e) => toggle(p.id, e.target.checked)} />
            ))}
          </div>
        </fieldset>
        {assign.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, assign.error)}</Alert>}
        {assign.isSuccess && <Alert tone="success">{t("shifts.assigned", { count: assign.data.items.length })}</Alert>}
        <Button type="submit" busy={assign.isPending} disabled={!form.shift_type_id || chosen.size === 0}>
          {t("shifts.assign")}
        </Button>
      </form>
      {assignments.data && assignments.data.items.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table hx-table--stack">
            <caption className="hx-visually-hidden">{t("shifts.current")}</caption>
            <thead>
              <tr>
                <th scope="col">{t("leave.person")}</th>
                <th scope="col">{t("shifts.shift")}</th>
                <th scope="col">{t("leave.when")}</th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {assignments.data.items.map((a) => (
                <tr key={a.id}>
                  <td>{a.employee_name}</td>
                  <td>{a.shift_type_name}</td>
                  <td>
                    {a.effective_to
                      ? t("leave.range", { start: formatDate(a.effective_from), end: formatDate(a.effective_to) })
                      : t("shifts.fromOn", { date: formatDate(a.effective_from) })}
                  </td>
                  <td className="row-actions">
                    <Button variant="ghost" busy={remove.isPending && remove.variables === a.id} onClick={() => remove.mutate(a.id)}>
                      {t("common.removeNamed", { name: a.employee_name })}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {remove.isError && <Alert tone="error">{problemMessage(t, remove.error)}</Alert>}
    </section>
  );
}
