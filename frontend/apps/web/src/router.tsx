import type { RouteObject } from "react-router";

import { AppLayout } from "./layout/AppLayout";
import { CalendarPage } from "./routes/admin/CalendarPage";
import { ChangeRequestsPage } from "./routes/admin/ChangeRequestsPage";
import { LeaveSetupPage } from "./routes/admin/LeaveSetupPage";
import { ProjectPage, ProjectsPage } from "./routes/admin/ProjectsPage";
import { ShiftsPage } from "./routes/admin/ShiftsPage";
import { WorkflowsPage } from "./routes/admin/WorkflowsPage";
import { ApprovalPage } from "./routes/approvals/ApprovalPage";
import { InboxPage } from "./routes/approvals/InboxPage";
import { AdminPage } from "./routes/AdminPage";
import { AnonymousOnly, RequireAuth } from "./routes/guards";
import { HomePage } from "./routes/HomePage";
import { AttendancePage } from "./routes/attendance/AttendancePage";
import { TeamAttendancePage } from "./routes/attendance/TeamAttendancePage";
import { LeavePage } from "./routes/leave/LeavePage";
import { TeamLeavePage } from "./routes/leave/TeamLeavePage";
import { LoginPage } from "./routes/LoginPage";
import { ProfilePage } from "./routes/me/ProfilePage";
import { NotFoundPage } from "./routes/NotFoundPage";
import { NotificationsPage } from "./routes/NotificationsPage";
import { EmployeePage, NewEmployeePage } from "./routes/people/EmployeePage";
import { ImportPage } from "./routes/people/ImportPage";
import { PeoplePage } from "./routes/people/PeoplePage";
import { ForgotPasswordPage, SetPasswordPage } from "./routes/PasswordPages";
import { OrganisationsPage } from "./routes/platform/OrganisationsPage";
import { RegisterPage } from "./routes/RegisterPage";
import { SsoCompletePage } from "./routes/SsoCompletePage";
import { SsoSettingsPage } from "./routes/admin/SsoSettingsPage";
import { AttendanceReportPage, LeaveReportPage, ProjectHoursReportPage, UtilisationReportPage } from "./routes/reports/ReportsPage";
import { TeamTimesheetsPage, TimesheetViewPage } from "./routes/timesheets/TeamTimesheetsPage";
import { TimesheetPage } from "./routes/timesheets/TimesheetPage";
import { BoardPage } from "./routes/planner/BoardPage";
import { IssueListPage } from "./routes/planner/IssueListPage";
import { IssuePage } from "./routes/planner/IssuePage";
import { PlannerProjectsPage } from "./routes/planner/PlannerProjectsPage";
import { TodosPage } from "./routes/todos/TodosPage";

const HR = ["hr_admin", "tenant_admin"] as const;

export const routes: RouteObject[] = [
  { path: "/login", element: <AnonymousOnly><LoginPage /></AnonymousOnly> },
  // An organisation's own sign-in link, e.g. /login/acme.
  { path: "/login/:org", element: <AnonymousOnly><LoginPage /></AnonymousOnly> },
  { path: "/register", element: <AnonymousOnly><RegisterPage /></AnonymousOnly> },
  { path: "/forgot-password", element: <AnonymousOnly><ForgotPasswordPage /></AnonymousOnly> },
  // Reachable signed in too: someone may open an invitation on a shared device.
  { path: "/set-password", element: <SetPasswordPage /> },
  // Single sign-on lands here with a one-time code.
  { path: "/sso/complete", element: <SsoCompletePage /> },
  {
    element: <RequireAuth><AppLayout /></RequireAuth>,
    children: [
      { index: true, element: <HomePage /> },
      { path: "me", element: <ProfilePage /> },
      { path: "attendance", element: <AttendancePage /> },
      { path: "attendance/team", element: <RequireAuth roles={["manager", ...HR]}><TeamAttendancePage /></RequireAuth> },
      { path: "reports", element: <RequireAuth roles={["manager", ...HR]}><LeaveReportPage /></RequireAuth> },
      { path: "reports/attendance", element: <RequireAuth roles={["manager", ...HR]}><AttendanceReportPage /></RequireAuth> },
      { path: "leave", element: <LeavePage /> },
      { path: "todos", element: <TodosPage /> },
      { path: "projects", element: <PlannerProjectsPage /> },
      { path: "projects/:id", element: <BoardPage /> },
      { path: "projects/:id/list", element: <IssueListPage /> },
      { path: "projects/:id/settings", element: <ProjectPage fromBoard /> },
      { path: "projects/:id/issues/new", element: <IssuePage /> },
      { path: "projects/:id/issues/:issueId", element: <IssuePage /> },
      { path: "timesheets", element: <TimesheetPage /> },
      { path: "timesheets/team", element: <RequireAuth roles={["manager", ...HR]}><TeamTimesheetsPage /></RequireAuth> },
      { path: "timesheets/:id", element: <TimesheetViewPage /> },
      { path: "reports/utilisation", element: <RequireAuth roles={["manager", ...HR]}><UtilisationReportPage /></RequireAuth> },
      { path: "reports/project-hours", element: <RequireAuth roles={[...HR]}><ProjectHoursReportPage /></RequireAuth> },
      { path: "admin/projects", element: <RequireAuth roles={[...HR]}><ProjectsPage /></RequireAuth> },
      { path: "admin/projects/:id", element: <RequireAuth roles={[...HR]}><ProjectPage /></RequireAuth> },
      { path: "leave/team", element: <TeamLeavePage /> },
      { path: "inbox", element: <InboxPage /> },
      { path: "approvals/:id", element: <ApprovalPage /> },
      { path: "notifications", element: <NotificationsPage /> },
      { path: "people", element: <RequireAuth roles={["manager", ...HR]}><PeoplePage /></RequireAuth> },
      { path: "people/new", element: <RequireAuth roles={[...HR]}><NewEmployeePage /></RequireAuth> },
      { path: "people/import", element: <RequireAuth roles={[...HR]}><ImportPage /></RequireAuth> },
      { path: "people/:id", element: <EmployeePage /> },
      { path: "admin", element: <RequireAuth roles={[...HR]}><AdminPage /></RequireAuth> },
      { path: "admin/calendars/:id", element: <RequireAuth roles={[...HR]}><CalendarPage /></RequireAuth> },
      { path: "admin/shifts", element: <RequireAuth roles={[...HR]}><ShiftsPage /></RequireAuth> },
      { path: "admin/leave", element: <RequireAuth roles={[...HR]}><LeaveSetupPage /></RequireAuth> },
      { path: "admin/sso", element: <RequireAuth roles={["tenant_admin"]}><SsoSettingsPage /></RequireAuth> },
      { path: "admin/workflows", element: <RequireAuth roles={[...HR]}><WorkflowsPage /></RequireAuth> },
      { path: "organisations", element: <RequireAuth roles={["platform_admin"]}><OrganisationsPage /></RequireAuth> },
      { path: "admin/requests", element: <RequireAuth roles={[...HR]}><ChangeRequestsPage /></RequireAuth> },
    ],
  },
  { path: "*", element: <NotFoundPage /> },
];
