import { Alert, Button, SelectField, TextField, type SelectOption } from "@ringi/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { fieldErrors, problemMessage } from "../../api/errors";

export interface FieldSpec {
  name: string;
  label: string;
  type?: "text" | "number" | "select";
  options?: SelectOption[];
  placeholder?: string;
  hint?: string;
  required?: boolean;
}

export interface OrgListProps<T extends { id: string; name: string }, F extends Record<string, string>> {
  title: string;
  titleId: string;
  items: T[];
  fields: FieldSpec[];
  queryKey: string;
  empty: string;
  addLabel: string;
  /** Extra cells shown after the name. */
  columns: { header: string; cell: (item: T) => ReactNode }[];
  toForm: (item?: T) => F;
  create: (form: F) => Promise<unknown>;
  update: (id: string, form: F) => Promise<unknown>;
  archive: (id: string) => Promise<unknown>;
}

/** A list of organisation records with inline add, edit and archive. */
export function OrgList<T extends { id: string; name: string }, F extends Record<string, string>>(props: OrgListProps<T, F>) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [editing, setEditing] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const invalidate = () => void qc.invalidateQueries({ queryKey: [props.queryKey] });
  const archive = useMutation({ mutationFn: props.archive, onSuccess: invalidate });

  return (
    <section aria-labelledby={props.titleId} className="org-list">
      <header className="org-list__head">
        <h2 id={props.titleId} className="section-title">
          {props.title}
        </h2>
        {!adding && (
          <Button variant="secondary" onClick={() => setAdding(true)}>
            {props.addLabel}
          </Button>
        )}
      </header>
      {adding && (
        <OrgForm
          fields={props.fields}
          initial={props.toForm()}
          submitLabel={t("common.add")}
          onCancel={() => setAdding(false)}
          onSubmit={async (f) => {
            await props.create(f);
            invalidate();
            setAdding(false);
          }}
        />
      )}
      {archive.isError && <Alert tone="error">{problemMessage(t, archive.error)}</Alert>}
      {props.items.length === 0 && !adding ? (
        <p className="empty">{props.empty}</p>
      ) : (
        <div className="hx-table-wrap">
          <table className="hx-table">
            <thead>
              <tr>
                <th scope="col">{t("org.name")}</th>
                {props.columns.map((c) => (
                  <th key={c.header} scope="col">
                    {c.header}
                  </th>
                ))}
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {props.items.map((item) =>
                editing === item.id ? (
                  <tr key={item.id}>
                    <td colSpan={props.columns.length + 2}>
                      <OrgForm
                        fields={props.fields}
                        initial={props.toForm(item)}
                        submitLabel={t("common.save")}
                        onCancel={() => setEditing(null)}
                        onSubmit={async (f) => {
                          await props.update(item.id, f);
                          invalidate();
                          setEditing(null);
                        }}
                      />
                    </td>
                  </tr>
                ) : (
                  <tr key={item.id}>
                    <td>{item.name}</td>
                    {props.columns.map((c) => (
                      <td key={c.header}>{c.cell(item)}</td>
                    ))}
                    <td className="row-actions">
                      <Button variant="ghost" onClick={() => setEditing(item.id)} aria-label={t("common.editNamed", { name: item.name })}>
                        {t("common.edit")}
                      </Button>
                      <Button
                        variant="ghost"
                        busy={archive.isPending && archive.variables === item.id}
                        aria-label={t("common.archiveNamed", { name: item.name })}
                        onClick={() => {
                          if (window.confirm(t("org.archiveConfirm", { name: item.name }))) archive.mutate(item.id);
                        }}
                      >
                        {t("common.archive")}
                      </Button>
                    </td>
                  </tr>
                ),
              )}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function OrgForm<F extends Record<string, string>>({
  fields,
  initial,
  submitLabel,
  onSubmit,
  onCancel,
}: {
  fields: FieldSpec[];
  initial: F;
  submitLabel: string;
  onSubmit: (f: F) => Promise<void>;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const [f, setF] = useState(initial);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const errs = fieldErrors(t, error);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await onSubmit(f);
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="org-form" noValidate onSubmit={(e) => void submit(e)}>
      {error !== null && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      <div className="form__grid">
        {fields.map((fs) =>
          fs.type === "select" ? (
            <SelectField
              key={fs.name}
              label={fs.label}
              value={f[fs.name] ?? ""}
              placeholder={fs.placeholder}
              options={fs.options ?? []}
              onChange={(e) => setF({ ...f, [fs.name]: e.target.value })}
              error={errs[fs.name]}
              hint={fs.hint}
            />
          ) : (
            <TextField
              key={fs.name}
              label={fs.label}
              type={fs.type ?? "text"}
              required={fs.required}
              value={f[fs.name] ?? ""}
              onChange={(e) => setF({ ...f, [fs.name]: e.target.value })}
              error={errs[fs.name]}
              hint={fs.hint}
            />
          ),
        )}
      </div>
      <div className="form__actions">
        <Button type="submit" busy={busy}>
          {submitLabel}
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}
