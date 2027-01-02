import { visibleNav } from "./nav";

describe("visibleNav", () => {
  it("shows only common items to employees", () => {
    expect(visibleNav(["employee"]).map((i) => i.to)).toEqual(["/", "/attendance", "/leave", "/todos", "/projects", "/timesheets", "/inbox", "/me"]);
  });

  it("shows the admin console to HR and tenant admins", () => {
    expect(visibleNav(["hr_admin"]).map((i) => i.to)).toContain("/admin");
    expect(visibleNav(["employee", "tenant_admin"]).map((i) => i.to)).toContain("/admin");
  });

  it("shows People to managers but not the admin console", () => {
    const items = visibleNav(["employee", "manager"]).map((i) => i.to);
    expect(items).toContain("/people");
    expect(items).not.toContain("/admin");
  });

  it("shows Organisations only to platform admins", () => {
    expect(visibleNav(["tenant_admin", "hr_admin"]).map((i) => i.to)).not.toContain("/organisations");
    expect(visibleNav(["employee", "platform_admin"]).map((i) => i.to)).toContain("/organisations");
  });

  it("shows nothing role-restricted without roles", () => {
    expect(visibleNav([]).every((i) => i.roles.length === 0)).toBe(true);
  });
});
