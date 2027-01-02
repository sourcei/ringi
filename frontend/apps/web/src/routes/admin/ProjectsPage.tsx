import type { Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, SelectField, Tag, TextAreaField, TextField } from "@ringi/ui";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { ColumnsEditor } from "../planner/ColumnsEditor";
import { formatHours } from "../timesheets/format";

type Project = Schemas["Project"];
type Client = Schemas["Client"];
type Task = Schemas["ProjectTask"];

const LIMIT = 200;

function useClients(archived = false) {
  return useQuery({
    queryKey: ["clients", archived],
    queryFn: () => unwrap(api.GET("/clients", { params: { query: { limit: LIMIT, include_archived: archived || undefined } } })),
  });
}

/** Lists projects and clients; HR adds and archives them here. */
export function ProjectsPage() {
  const { t } = useTranslation();
  return (
    <section aria-labelledby="projects-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="projects-title" className="page-title">
        {t("projects.title")}
      </h1>
      <p className="lede">{t("projects.lede")}</p>
      <ProjectList />
      <ClientList />
    </section>
  );
}

function ProjectList() {
  const { t } = useTranslation();
  const [archived, setArchived] = useState(false);
  const [adding, setAdding] = useState(false);
  const projects = useQuery({
    queryKey: ["projects", archived],
    queryFn: () => unwrap(api.GET("/projects", { params: { query: { limit: LIMIT, include_archived: archived || undefined } } })),
  });
  const navigate = useNavigate();
  return (
    <section aria-labelledby="pl-title" className="panel">
      <div className="page-head">
        <h2 id="pl-title" className="section-title">
          {t("projects.projects")}
        </h2>
        {!adding && (
          <Button variant="secondary" onClick={() => setAdding(true)}>
            {t("projects.addProject")}
          </Button>
        )}
      </div>
      {adding && <ProjectForm onDone={(p) => (p ? navigate(`/admin/projects/${p.id}`) : setAdding(false))} />}
      <CheckboxField label={t("projects.showArchived")} checked={archived} onChange={(e) => setArchived(e.target.checked)} />
      {projects.isError && <Alert tone="error">{problemMessage(t, projects.error)}</Alert>}
      {projects.isSuccess && projects.data.items.length === 0 && <p className="empty">{t("projects.noProjects")}</p>}
      {projects.data && projects.data.items.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table hx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t("projects.name")}</th>
                <th scope="col">{t("projects.client")}</th>
                <th scope="col" className="num">
                  {t("projects.budget")}
                </th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {projects.data.items.map((p) => (
                <tr key={p.id}>
                  <td>
                    {p.name} {p.code && <span className="muted">{p.code}</span>} {p.archived && <Tag>{t("projects.archived")}</Tag>}
                  </td>
                  <td>{p.client_name ?? ""}</td>
                  <td className="num">{p.budget_minutes ? formatHours(p.budget_minutes) : ""}</td>
                  <td className="row-actions">
                    <Link to={`/admin/projects/${p.id}`}>{t("projects.manage", { name: p.name })}</Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

/** Creates a project, or edits one. onDone gets the project when it is new. */
export function ProjectForm({ project, onDone }: { project?: Project; onDone: (p?: Project) => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const clients = useClients();
  const [v, setV] = useState({
    name: project?.name ?? "",
    key: project?.key ?? "",
    track_time: project?.track_time ?? true,
    code: project?.code ?? "",
    client_id: project?.client_id ?? "",
    description: project?.description ?? "",
    budget: project?.budget_minutes ? String(project.budget_minutes / 60) : "",
  });
  const save = useMutation({
    mutationFn: () => {
      const hours = Number(v.budget.replace(",", "."));
      const body = {
        name: v.name.trim(),
        key: v.key.trim() || undefined,
        track_time: v.track_time,
        code: v.code.trim() || undefined,
        client_id: v.client_id || undefined,
        description: v.description.trim() || undefined,
        budget_minutes: v.budget.trim() && hours > 0 ? Math.round(hours * 60) : undefined,
      };
      return unwrap(
        project
          ? api.PUT("/projects/{id}", { params: { path: { id: project.id } }, body })
          : api.POST("/projects", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body }),
      );
    },
    onSuccess: (p) => {
      void qc.invalidateQueries({ queryKey: ["projects"] });
      void qc.invalidateQueries({ queryKey: ["board", p.id] });
      qc.setQueryData(["project", p.id], p);
      onDone(project ? undefined : p);
    },
  });
  const errs = fieldErrors(t, save.error);
  // Keep an archived client selectable when it is already the project's client.
  const clientOptions = (clients.data?.items ?? []).filter((c) => !c.archived || c.id === project?.client_id);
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
        <TextField label={t("projects.name")} value={v.name} maxLength={200} onChange={(e) => setV({ ...v, name: e.target.value })} error={errs.name} />
        <TextField
          label={t("projects.key")}
          hint={t(project ? "projects.keyHint" : "projects.keyHintNew")}
          value={v.key}
          maxLength={10}
          onChange={(e) => setV({ ...v, key: e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, "") })}
          error={errs.key}
        />
        <TextField label={t("projects.code")} hint={t("projects.codeHint")} value={v.code} maxLength={30} onChange={(e) => setV({ ...v, code: e.target.value })} error={errs.code} />
        <SelectField
          label={t("projects.client")}
          value={v.client_id}
          onChange={(e) => setV({ ...v, client_id: e.target.value })}
          options={[{ value: "", label: t("projects.noClient") }, ...clientOptions.map((c) => ({ value: c.id, label: c.name }))]}
          error={errs.client_id}
        />
        <TextField
          label={t("projects.budget")}
          hint={t("projects.budgetHint")}
          inputMode="decimal"
          value={v.budget}
          onChange={(e) => setV({ ...v, budget: e.target.value })}
          error={errs.budget_minutes}
        />
      </div>
      <CheckboxField label={t("projects.trackTime")} checked={v.track_time} onChange={(e) => setV({ ...v, track_time: e.target.checked })} />
      <TextAreaField label={t("projects.description")} value={v.description} maxLength={1000} onChange={(e) => setV({ ...v, description: e.target.value })} error={errs.description} />
      {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending}>
          {t("common.save")}
        </Button>
        <Button type="button" variant="ghost" onClick={() => onDone()}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

function ClientList() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [archived, setArchived] = useState(false);
  const clients = useClients(archived);
  const [editing, setEditing] = useState<Client | "new" | null>(null);
  const [name, setName] = useState("");
  const start = (c: Client | "new") => {
    setEditing(c);
    setName(c === "new" ? "" : c.name);
  };
  const done = () => {
    void qc.invalidateQueries({ queryKey: ["clients"] });
    void qc.invalidateQueries({ queryKey: ["projects"] });
    setEditing(null);
  };
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        editing && editing !== "new"
          ? api.PUT("/clients/{id}", { params: { path: { id: editing.id } }, body: { name: name.trim() } })
          : api.POST("/clients", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body: { name: name.trim() } }),
      ),
    onSuccess: done,
  });
  const archive = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/clients/{id}", { params: { path: { id } } })),
    onSuccess: done,
  });
  const errs = fieldErrors(t, save.error);
  return (
    <section aria-labelledby="cl-title" className="panel">
      <div className="page-head">
        <h2 id="cl-title" className="section-title">
          {t("projects.clients")}
        </h2>
        {editing === null && (
          <Button variant="secondary" onClick={() => start("new")}>
            {t("projects.addClient")}
          </Button>
        )}
      </div>
      {editing !== null && (
        <form
          className="org-form"
          noValidate
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <TextField label={t("projects.name")} value={name} maxLength={200} onChange={(e) => setName(e.target.value)} error={errs.name} />
          {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
          {archive.isError && <Alert tone="error">{problemMessage(t, archive.error)}</Alert>}
          <div className="form__actions">
            <Button type="submit" busy={save.isPending}>
              {t("common.save")}
            </Button>
            <Button type="button" variant="ghost" onClick={() => setEditing(null)}>
              {t("common.cancel")}
            </Button>
            {editing !== "new" && !editing.archived && (
              <Button type="button" variant="danger" busy={archive.isPending} onClick={() => archive.mutate(editing.id)}>
                {t("common.archiveNamed", { name: editing.name })}
              </Button>
            )}
          </div>
        </form>
      )}
      <CheckboxField label={t("projects.showArchived")} checked={archived} onChange={(e) => setArchived(e.target.checked)} />
      {clients.isSuccess && clients.data.items.length === 0 && <p className="empty">{t("projects.noClients")}</p>}
      {clients.data && clients.data.items.length > 0 && (
        <ul className="ts-client-list">
          {clients.data.items.map((c) => (
            <li key={c.id}>
              <span>
                {c.name} {c.archived && <Tag>{t("projects.archived")}</Tag>}
              </span>
              {!c.archived && (
                <Button variant="ghost" onClick={() => start(c)}>
                  {t("common.editNamed", { name: c.name })}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/**
 * One project's settings: details, tasks, members and columns. HR opens it
 * from the admin console, leads from the project's board.
 */
export function ProjectPage({ fromBoard = false }: { fromBoard?: boolean }) {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const project = useQuery({ queryKey: ["project", id], queryFn: () => unwrap(api.GET("/projects/{id}", { params: { path: { id } } })) });
  const [editing, setEditing] = useState(false);
  const archive = useMutation({
    mutationFn: () => unwrap(api.DELETE("/projects/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["projects"] });
      navigate(fromBoard ? "/projects" : "/admin/projects");
    },
  });
  const p = project.data;
  return (
    <section aria-labelledby="project-title">
      <p className="breadcrumb">
        {fromBoard ? <Link to={`/projects/${id}`}>{p?.name ?? t("planner.board")}</Link> : <Link to="/admin/projects">{t("projects.backToProjects")}</Link>}
      </p>
      {project.isError && <Alert tone="error">{problemMessage(t, project.error)}</Alert>}
      {project.isPending && <p role="status">{t("app.loading")}</p>}
      {p && (
        <>
          <div className="page-head">
            <h1 id="project-title" className="page-title">
              {p.name} {p.archived && <Tag>{t("projects.archived")}</Tag>}
            </h1>
            {!editing && !p.archived && (
              <div className="page-head__actions">
                <Button variant="secondary" onClick={() => setEditing(true)}>
                  {t("common.editNamed", { name: p.name })}
                </Button>
                <Button variant="danger" busy={archive.isPending} onClick={() => archive.mutate()}>
                  {t("common.archiveNamed", { name: p.name })}
                </Button>
              </div>
            )}
          </div>
          {archive.isError && <Alert tone="error">{problemMessage(t, archive.error)}</Alert>}
          {editing ? (
            <ProjectForm project={p} onDone={() => setEditing(false)} />
          ) : (
            <dl className="ts-project-facts">
              <dt>{t("projects.key")}</dt>
              <dd>{p.key}</dd>
              <dt>{t("projects.trackTime")}</dt>
              <dd>{t(p.track_time ? "projects.yes" : "projects.no")}</dd>
              {p.code && (
                <>
                  <dt>{t("projects.code")}</dt>
                  <dd>{p.code}</dd>
                </>
              )}
              <dt>{t("projects.client")}</dt>
              <dd>{p.client_name ?? t("projects.noClient")}</dd>
              {p.budget_minutes && (
                <>
                  <dt>{t("projects.budget")}</dt>
                  <dd className="num">{formatHours(p.budget_minutes)}</dd>
                </>
              )}
              {p.description && (
                <>
                  <dt>{t("projects.description")}</dt>
                  <dd>{p.description}</dd>
                </>
              )}
            </dl>
          )}
          {p.track_time && <Tasks projectId={p.id} tasks={p.tasks} readOnly={p.archived} />}
          <Members projectId={p.id} members={p.members} readOnly={p.archived} />
          {!p.archived && <ColumnsEditor projectId={p.id} />}
        </>
      )}
    </section>
  );
}

function Tasks({ projectId, tasks, readOnly }: { projectId: string; tasks: Task[]; readOnly: boolean }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [name, setName] = useState("");
  const [billable, setBillable] = useState(true);
  const refresh = () => void qc.invalidateQueries({ queryKey: ["project", projectId] });
  const add = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/projects/{id}/tasks", {
          params: { path: { id: projectId }, header: { "Idempotency-Key": idempotencyKey() } },
          body: { name: name.trim(), billable },
        }),
      ),
    onSuccess: () => {
      setName("");
      refresh();
    },
  });
  const toggle = useMutation({
    mutationFn: (task: Task) => unwrap(api.PUT("/project-tasks/{id}", { params: { path: { id: task.id } }, body: { name: task.name, billable: !task.billable } })),
    onSuccess: refresh,
  });
  const archive = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/project-tasks/{id}", { params: { path: { id } } })),
    onSuccess: refresh,
  });
  const errs = fieldErrors(t, add.error);
  const active = tasks.filter((x) => !x.archived);
  return (
    <section aria-labelledby="tasks-title" className="panel">
      <h2 id="tasks-title" className="section-title">
        {t("projects.tasks")}
      </h2>
      {active.length === 0 && <p className="empty">{t("projects.noTasks")}</p>}
      {tasks.length > 0 && (
        <ul className="ts-task-list">
          {tasks.map((task) => (
            <li key={task.id} className={task.archived ? "is-archived" : undefined}>
              <span className="ts-task-list__name">{task.name}</span>
              {task.archived ? (
                <Tag>{t("projects.archived")}</Tag>
              ) : (
                <>
                  <Tag tone={task.billable ? "positive" : "neutral"}>{task.billable ? t("projects.billable") : t("projects.nonBillable")}</Tag>
                  {!readOnly && (
                    <span className="ts-task-list__actions">
                      <Button variant="ghost" busy={toggle.isPending && toggle.variables?.id === task.id} onClick={() => toggle.mutate(task)}>
                        {task.billable ? t("projects.nonBillable") : t("projects.billable")}
                      </Button>
                      <Button variant="ghost" busy={archive.isPending && archive.variables === task.id} onClick={() => archive.mutate(task.id)}>
                        {t("common.archiveNamed", { name: task.name })}
                      </Button>
                    </span>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      {(toggle.isError || archive.isError) && <Alert tone="error">{problemMessage(t, toggle.error ?? archive.error)}</Alert>}
      {!readOnly && (
        <form
          className="ts-task-form"
          noValidate
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            add.mutate();
          }}
        >
          <TextField label={t("projects.taskName")} value={name} maxLength={200} onChange={(e) => setName(e.target.value)} error={errs.name} />
          <CheckboxField label={t("projects.billable")} checked={billable} onChange={(e) => setBillable(e.target.checked)} />
          <Button type="submit" variant="secondary" busy={add.isPending} disabled={!name.trim()}>
            {t("projects.addTask")}
          </Button>
          {add.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, add.error)}</Alert>}
        </form>
      )}
    </section>
  );
}

function Members({ projectId, members, readOnly }: { projectId: string; members: Schemas["ProjectMember"][]; readOnly: boolean }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [filter, setFilter] = useState("");
  const people = useQuery({
    queryKey: ["project-people", projectId, filter.trim()],
    queryFn: () => unwrap(api.GET("/projects/{id}/people", { params: { path: { id: projectId }, query: { q: filter.trim() || undefined } } })),
    enabled: !readOnly,
    placeholderData: keepPreviousData,
  });
  const [chosen, setChosen] = useState<Map<string, string>>(() => new Map(members.map((m) => [m.employee_id, m.employee_name])));
  const [leads, setLeads] = useState<Set<string>>(() => new Set(members.filter((m) => m.lead).map((m) => m.employee_id)));
  const save = useMutation({
    mutationFn: () => unwrap(api.PUT("/projects/{id}/members", { params: { path: { id: projectId } }, body: { employee_ids: [...chosen.keys()], lead_ids: [...leads] } })),
    onSuccess: (p) => {
      qc.setQueryData(["project", projectId], p);
      void qc.invalidateQueries({ queryKey: ["board", projectId] });
    },
  });
  const original = new Set(members.map((m) => m.employee_id));
  const originalLeads = new Set(members.filter((m) => m.lead).map((m) => m.employee_id));
  const differs = (a: Set<string>, b: Set<string>) => a.size !== b.size || [...a].some((id) => !b.has(id));
  const dirty = differs(new Set(chosen.keys()), original) || differs(leads, originalLeads);
  // Members and people just chosen stay listed, whatever the search finds.
  const everyone = new Map<string, string>([...members.map((m) => [m.employee_id, m.employee_name] as const), ...chosen]);
  for (const p of people.data?.items ?? []) everyone.set(p.employee_id, p.employee_name);
  const visible = [...everyone.entries()]
    .filter(([, name]) => name.toLowerCase().includes(filter.trim().toLowerCase()))
    .sort((a, b) => a[1].localeCompare(b[1]));
  const toggleLead = (id: string, on: boolean) => {
    save.reset();
    setLeads((cur) => {
      const next = new Set(cur);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  };
  const toggle = (id: string, name: string, on: boolean) => {
    save.reset();
    setChosen((cur) => {
      const next = new Map(cur);
      if (on) next.set(id, name);
      else next.delete(id);
      return next;
    });
    if (!on) toggleLead(id, false);
  };
  return (
    <section aria-labelledby="members-title" className="panel">
      <h2 id="members-title" className="section-title">
        {t("projects.members")} <span className="muted">{t("projects.membersCount", { count: members.length })}</span>
      </h2>
      {readOnly ? (
        <ul className="ts-member-list">
          {members.map((m) => (
            <li key={m.employee_id}>
              {m.employee_name} {m.lead && <Tag>{t("projects.lead")}</Tag>}
            </li>
          ))}
        </ul>
      ) : (
        <form
          className="org-form"
          noValidate
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <fieldset className="form__section people-pick">
            <legend>{t("projects.who", { count: chosen.size })}</legend>
            <TextField label={t("people.search")} value={filter} onChange={(e) => setFilter(e.target.value)} />
            <div className="people-pick__list">
              {visible.map(([pid, name]) => (
                <CheckboxField key={pid} label={name} checked={chosen.has(pid)} onChange={(e) => toggle(pid, name, e.target.checked)} />
              ))}
            </div>
            <p className="muted">{t("projects.peopleHint")}</p>
          </fieldset>
          {chosen.size > 0 && (
            <fieldset className="form__section people-pick">
              <legend>{t("projects.leads")}</legend>
              <p className="muted">{t("projects.leadsHint")}</p>
              <div className="people-pick__list">
                {[...chosen]
                  .sort((a, b) => a[1].localeCompare(b[1]))
                  .map(([pid, name]) => (
                    <CheckboxField key={pid} label={t("projects.leadNamed", { name })} checked={leads.has(pid)} onChange={(e) => toggleLead(pid, e.target.checked)} />
                  ))}
              </div>
            </fieldset>
          )}
          {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
          {save.isSuccess && !dirty && <Alert tone="success">{t("projects.membersSaved")}</Alert>}
          <Button type="submit" busy={save.isPending} disabled={!dirty}>
            {t("projects.saveMembers")}
          </Button>
        </form>
      )}
    </section>
  );
}
