import type { Schemas } from "@ringi/api-client";
import { Alert, Button, TextAreaField } from "@ringi/ui";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";

const TEMPLATE =
  "employee_code,first_name,last_name,work_email,date_of_joining,company,branch,department,designation,manager_code,employment_type,phone,date_of_birth,gender\n";

type Result = Schemas["ImportResult"];

export function ImportPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [csv, setCsv] = useState("");
  const [result, setResult] = useState<Result | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState<"check" | "import" | null>(null);

  async function run(dryRun: boolean) {
    setBusy(dryRun ? "check" : "import");
    setError(null);
    try {
      const res = await unwrap(
        api.POST("/employees/import", {
          params: { query: { dry_run: dryRun }, header: { "Idempotency-Key": idempotencyKey() } },
          body: csv,
          bodySerializer: (b: string) => b,
          headers: { "Content-Type": "text/csv" },
        }),
      );
      setResult(res);
      if (!dryRun && res.errors.length === 0) void qc.invalidateQueries({ queryKey: ["employees"] });
    } catch (e) {
      setError(e);
    } finally {
      setBusy(null);
    }
  }

  async function onFile(file: File | undefined) {
    if (!file) return;
    setCsv(await file.text());
    setResult(null);
  }

  const templateHref = `data:text/csv;charset=utf-8,${encodeURIComponent(TEMPLATE)}`;
  const done = result && !result.dry_run && result.errors.length === 0;

  return (
    <section aria-labelledby="import-title">
      <p className="breadcrumb">
        <Link to="/people">{t("people.title")}</Link>
      </p>
      <h1 id="import-title" className="page-title">
        {t("import.title")}
      </h1>
      <p className="lede">{t("import.lede")}</p>
      <p>
        <a href={templateHref} download="ringi-employees.csv">
          {t("import.template")}
        </a>
      </p>

      <div className="hx-field">
        <label className="hx-field__label" htmlFor="import-file">
          {t("import.file")}
        </label>
        <input id="import-file" type="file" accept=".csv,text/csv" onChange={(e) => void onFile(e.target.files?.[0])} />
      </div>
      <TextAreaField label={t("import.paste")} value={csv} rows={10} spellCheck={false} onChange={(e) => setCsv(e.target.value)} className="mono" />

      {error !== null && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      <div className="form__actions">
        <Button variant="secondary" busy={busy === "check"} disabled={!csv.trim()} onClick={() => void run(true)}>
          {t("import.check")}
        </Button>
        <Button busy={busy === "import"} disabled={!csv.trim()} onClick={() => void run(false)}>
          {t("import.run")}
        </Button>
      </div>

      {result && (
        <section aria-live="polite" className="panel">
          {result.errors.length === 0 ? (
            <Alert tone="success">
              {done ? t("import.created", { count: result.created }) : t("import.ready", { count: result.created })}
            </Alert>
          ) : (
            <>
              <Alert tone="error">{t("import.problems", { count: result.errors.length, rows: result.total_rows })}</Alert>
              <div className="hx-table-wrap">
                <table className="hx-table">
                  <thead>
                    <tr>
                      <th scope="col">{t("import.row")}</th>
                      <th scope="col">{t("import.column")}</th>
                      <th scope="col">{t("import.problem")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.errors.map((e, i) => (
                      <tr key={i}>
                        <td className="hx-table__num">{e.row === 0 ? t("import.header") : e.row}</td>
                        <td>{e.field}</td>
                        <td>{t(`errors.${e.code}` as never, { defaultValue: t("errors.invalid") })}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </section>
      )}
    </section>
  );
}
