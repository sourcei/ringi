import { Alert, Button } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { idempotencyKey, unwrap, useOrgLists } from "../api/query";
import { OrgList } from "./admin/OrgList";
import { SetupGuide } from "./admin/SetupGuide";
import { PalettePicker } from "../layout/PalettePicker";
import { setOrganisationPalette, type Palette } from "../theme";
import { countryOptions, currencyOptions } from "../i18n/regions";

const opt = (v: string) => (v === "" ? undefined : v);
const num = (v: string) => (v === "" ? undefined : Number(v));
const header = () => ({ "Idempotency-Key": idempotencyKey() });

export function AdminPage() {
  const { t, i18n } = useTranslation();
  const { hasRole } = useAuth();
  const org = useOrgLists();
  const countries = countryOptions(i18n.language);
  const currencies = currencyOptions(i18n.language);
  const companyOptions = org.companies.map((c) => ({ value: c.id, label: c.name }));
  const calendarOptions = org.calendars.map((c) => ({ value: c.id, label: c.name }));
  const companyName = (id: string) => org.companies.find((c) => c.id === id)?.name ?? "";
  const firstCompany = org.companies[0]?.id ?? "";

  return (
    <div className="admin">
      <header className="page-head">
        <div>
          <h1 className="page-title">{t("admin.title")}</h1>
          <p className="lede">{t("admin.lede")}</p>
        </div>
        <nav aria-label={t("admin.sectionsLabel")} className="page-head__actions">
          <Link className="hx-button hx-button--secondary" to="/admin/shifts">
            {t("admin.shiftsLink")}
          </Link>
          <Link className="hx-button hx-button--secondary" to="/admin/projects">
            {t("admin.projectsLink")}
          </Link>
          <Link className="hx-button hx-button--secondary" to="/admin/leave">
            {t("admin.leaveLink")}
          </Link>
          <Link className="hx-button hx-button--secondary" to="/admin/workflows">
            {t("admin.workflowsLink")}
          </Link>
          <Link className="hx-button hx-button--secondary" to="/admin/requests">
            {t("nav.requests")}
          </Link>
          {hasRole("tenant_admin") ? (
            <Link className="hx-button hx-button--secondary" to="/admin/sso">
              {t("admin.ssoLink")}
            </Link>
          ) : null}
        </nav>
      </header>

      <SetupGuide />
      <SignInLink />
      <OrganisationAppearance />

      <OrgList
        title={t("org.companies")}
        titleId="companies"
        queryKey="companies"
        items={org.companies}
        empty={t("org.companiesEmpty")}
        addLabel={t("org.addCompany")}
        columns={[
          { header: t("org.country"), cell: (c) => c.country_code },
          { header: t("org.currency"), cell: (c) => c.currency_code },
        ]}
        fields={[
          { name: "name", label: t("org.name"), required: true },
          { name: "legal_name", label: t("org.legalName") },
          { name: "country_code", label: t("org.country"), type: "select", options: countries, placeholder: t("org.chooseCountry"), required: true },
          { name: "currency_code", label: t("org.currency"), type: "select", options: currencies, placeholder: t("org.chooseCurrency"), required: true },
        ]}
        toForm={(c) => ({ name: c?.name ?? "", legal_name: c?.legal_name ?? "", country_code: c?.country_code ?? "", currency_code: c?.currency_code ?? "" })}
        create={(f) =>
          unwrap(api.POST("/companies", { params: { header: header() }, body: { name: f.name, legal_name: opt(f.legal_name), country_code: f.country_code.toUpperCase(), currency_code: f.currency_code.toUpperCase() } }))
        }
        update={(id, f) =>
          unwrap(api.PUT("/companies/{id}", { params: { path: { id } }, body: { name: f.name, legal_name: opt(f.legal_name), country_code: f.country_code.toUpperCase(), currency_code: f.currency_code.toUpperCase() } }))
        }
        archive={(id) => unwrap(api.DELETE("/companies/{id}", { params: { path: { id } } }))}
      />

      <OrgList
        title={t("org.branches")}
        titleId="branches"
        queryKey="branches"
        items={org.branches}
        empty={t("org.branchesEmpty")}
        addLabel={t("org.addBranch")}
        columns={[
          { header: t("org.company"), cell: (b) => companyName(b.company_id) },
          { header: t("org.timeZone"), cell: (b) => b.time_zone },
          { header: t("org.region"), cell: (b) => b.region ?? "" },
          { header: t("org.geofence"), cell: (b) => (b.geofence_radius_m ? t("org.metres", { count: b.geofence_radius_m }) : "") },
        ]}
        fields={[
          { name: "name", label: t("org.name"), required: true },
          { name: "company_id", label: t("org.company"), type: "select", options: companyOptions },
          { name: "time_zone", label: t("org.timeZone"), hint: t("org.timeZoneHint"), required: true },
          { name: "holiday_calendar_id", label: t("org.holidayCalendar"), type: "select", options: calendarOptions, placeholder: t("common.none") },
          { name: "region", label: t("org.region"), hint: t("org.regionHint") },
          { name: "address", label: t("org.address") },
          { name: "latitude", label: t("org.latitude"), type: "number" },
          { name: "longitude", label: t("org.longitude"), type: "number" },
          { name: "geofence_radius_m", label: t("org.geofenceRadius"), type: "number", hint: t("org.geofenceHint") },
        ]}
        toForm={(b): BranchForm => ({
          name: b?.name ?? "",
          company_id: b?.company_id ?? firstCompany,
          time_zone: b?.time_zone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
          holiday_calendar_id: b?.holiday_calendar_id ?? "",
          region: b?.region ?? "",
          address: b?.address ?? "",
          latitude: b?.latitude?.toString() ?? "",
          longitude: b?.longitude?.toString() ?? "",
          geofence_radius_m: b?.geofence_radius_m?.toString() ?? "",
        })}
        create={(f) => unwrap(api.POST("/branches", { params: { header: header() }, body: branchBody(f) }))}
        update={(id, f) => unwrap(api.PUT("/branches/{id}", { params: { path: { id } }, body: branchBody(f) }))}
        archive={(id) => unwrap(api.DELETE("/branches/{id}", { params: { path: { id } } }))}
      />

      <OrgList
        title={t("org.departments")}
        titleId="departments"
        queryKey="departments"
        items={org.departments}
        empty={t("org.departmentsEmpty")}
        addLabel={t("org.addDepartment")}
        columns={[
          { header: t("org.company"), cell: (d) => companyName(d.company_id) },
          { header: t("org.parent"), cell: (d) => org.departments.find((p) => p.id === d.parent_id)?.name ?? "" },
        ]}
        fields={[
          { name: "name", label: t("org.name"), required: true },
          { name: "company_id", label: t("org.company"), type: "select", options: companyOptions },
          { name: "parent_id", label: t("org.parent"), type: "select", placeholder: t("common.none"), options: org.departments.map((d) => ({ value: d.id, label: d.name })) },
        ]}
        toForm={(d) => ({ name: d?.name ?? "", company_id: d?.company_id ?? firstCompany, parent_id: d?.parent_id ?? "" })}
        create={(f) => unwrap(api.POST("/departments", { params: { header: header() }, body: { name: f.name, company_id: f.company_id, parent_id: opt(f.parent_id) } }))}
        update={(id, f) => unwrap(api.PUT("/departments/{id}", { params: { path: { id } }, body: { name: f.name, company_id: f.company_id, parent_id: opt(f.parent_id) } }))}
        archive={(id) => unwrap(api.DELETE("/departments/{id}", { params: { path: { id } } }))}
      />

      <OrgList
        title={t("org.designations")}
        titleId="designations"
        queryKey="designations"
        items={org.designations}
        empty={t("org.designationsEmpty")}
        addLabel={t("org.addDesignation")}
        columns={[{ header: t("org.grade"), cell: (d) => d.grade ?? "" }]}
        fields={[
          { name: "name", label: t("org.name"), required: true },
          { name: "grade", label: t("org.grade") },
        ]}
        toForm={(d) => ({ name: d?.name ?? "", grade: d?.grade ?? "" })}
        create={(f) => unwrap(api.POST("/designations", { params: { header: header() }, body: { name: f.name, grade: opt(f.grade) } }))}
        update={(id, f) => unwrap(api.PUT("/designations/{id}", { params: { path: { id } }, body: { name: f.name, grade: opt(f.grade) } }))}
        archive={(id) => unwrap(api.DELETE("/designations/{id}", { params: { path: { id } } }))}
      />

      <OrgList
        title={t("org.calendars")}
        titleId="calendars"
        queryKey="holiday-calendars"
        items={org.calendars}
        empty={t("org.calendarsEmpty")}
        addLabel={t("org.addCalendar")}
        columns={[
          { header: t("org.country"), cell: (c) => c.country_code ?? "" },
          { header: t("org.holidays"), cell: (c) => <Link to={`/admin/calendars/${c.id}`}>{t("org.manageHolidays")}</Link> },
        ]}
        fields={[
          { name: "name", label: t("org.name"), required: true },
          { name: "country_code", label: t("org.country"), type: "select", options: countries, placeholder: t("org.noCountry") },
        ]}
        toForm={(c) => ({ name: c?.name ?? "", country_code: c?.country_code ?? "" })}
        create={(f) => unwrap(api.POST("/holiday-calendars", { params: { header: header() }, body: { name: f.name, country_code: opt(f.country_code.toUpperCase()) } }))}
        update={(id, f) => unwrap(api.PUT("/holiday-calendars/{id}", { params: { path: { id } }, body: { name: f.name, country_code: opt(f.country_code.toUpperCase()) } }))}
        archive={(id) => unwrap(api.DELETE("/holiday-calendars/{id}", { params: { path: { id } } }))}
      />
    </div>
  );
}

interface BranchForm extends Record<string, string> {
  name: string;
  company_id: string;
  time_zone: string;
  holiday_calendar_id: string;
  region: string;
  address: string;
  latitude: string;
  longitude: string;
  geofence_radius_m: string;
}

function branchBody(f: BranchForm) {
  return {
    name: f.name,
    company_id: f.company_id,
    time_zone: f.time_zone,
    holiday_calendar_id: opt(f.holiday_calendar_id),
    region: opt(f.region),
    address: opt(f.address),
    latitude: num(f.latitude),
    longitude: num(f.longitude),
    geofence_radius_m: num(f.geofence_radius_m),
  };
}

/** The organisation's own sign-in address, for HR to share with everyone. */
function SignInLink() {
  const { t } = useTranslation();
  const { session } = useAuth();
  const [copied, setCopied] = useState(false);
  if (!session) return null;
  const link = `${window.location.origin}/login/${session.tenant.slug}`;
  return (
    <section aria-labelledby="signin-link" className="panel">
      <h2 id="signin-link" className="section-title">
        {t("admin.signInLinkTitle")}
      </h2>
      <p className="muted">{t("admin.signInLinkHelp")}</p>
      <p>
        <code className="invite-link">{link}</code>
      </p>
      <Button variant="secondary" onClick={() => void navigator.clipboard?.writeText(link).then(() => setCopied(true))}>
        {copied ? t("organisations.copied") : t("organisations.copy")}
      </Button>
    </section>
  );
}

/** The organisation's default colours. Only tenant admins can change them. */
function OrganisationAppearance() {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  const queryClient = useQueryClient();
  const canManage = hasRole("tenant_admin");
  const current = useQuery({
    queryKey: ["organisation-appearance"],
    queryFn: () => unwrap(api.GET("/organisation/appearance")),
    enabled: canManage,
  });
  const save = useMutation({
    mutationFn: (palette: Palette) => unwrap(api.PUT("/organisation/appearance", { body: { palette } })),
    onSuccess: (data) => {
      queryClient.setQueryData(["organisation-appearance"], data);
      setOrganisationPalette(data.palette);
    },
  });
  if (!canManage || !current.data) return null;
  const value = save.isPending && save.variables ? save.variables : current.data.palette;
  return (
    <section aria-labelledby="org-appearance" className="panel">
      <h2 id="org-appearance" className="section-title">
        {t("palette.adminTitle")}
      </h2>
      <p className="muted">{t("palette.adminHelp")}</p>
      <PalettePicker<Palette>
        legend={t("palette.label")}
        value={value}
        onChange={(p) => save.mutate(p)}
        disabled={save.isPending}
        options={[
          { value: "slate", preview: "slate", label: t("palette.slate"), hint: t("palette.slateHint") },
          { value: "paper", preview: "paper", label: t("palette.paper"), hint: t("palette.paperHint") },
        ]}
      />
      <p role="status" className="muted">
        {save.isSuccess ? t("palette.saved", { name: t(`palette.${save.data.palette}`) }) : null}
      </p>
      {save.isError ? <Alert tone="error">{t("palette.failed")}</Alert> : null}
    </section>
  );
}
