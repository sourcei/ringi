package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/attendance"
	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/leave"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
)

type demoPerson struct {
	code, first, last, dept, desig, branch, manager, gender, joined string
	roles                                                           []authz.Role
}

// demoPeople is a three-level hierarchy: the admin (E001), department heads,
// and their teams.
var demoPeople = []demoPerson{
	{"E002", "Priya", "Nair", "People", "Head of People", "Bengaluru", "E001", "female", "2021-04-01", []authz.Role{authz.RoleHRAdmin}},
	{"E003", "Arjun", "Mehta", "Engineering", "Engineering Manager", "Bengaluru", "E001", "male", "2021-06-14", nil},
	{"E004", "Fatima", "Al Mansouri", "Sales", "Sales Manager", "Dubai", "E001", "female", "2022-01-10", nil},
	{"E005", "Rahul", "Verma", "Finance", "Finance Manager", "Bengaluru", "E001", "male", "2022-03-01", nil},
	{"E006", "Ananya", "Rao", "People", "HR Executive", "Bengaluru", "E002", "female", "2023-02-06", []authz.Role{authz.RoleHRAdmin}},
	{"E007", "Kavya", "Iyer", "Engineering", "Software Engineer", "Bengaluru", "E003", "female", "2023-07-03", nil},
	{"E008", "Vikram", "Singh", "Engineering", "Senior Software Engineer", "Bengaluru", "E003", "male", "2022-09-12", nil},
	{"E009", "Neha", "Kulkarni", "Engineering", "Software Engineer", "Bengaluru", "E003", "female", "2024-01-15", nil},
	{"E010", "Aditya", "Joshi", "Engineering", "QA Engineer", "Bengaluru", "E003", "male", "2024-05-20", nil},
	{"E011", "Sneha", "Pillai", "Engineering", "Product Designer", "Bengaluru", "E003", "female", "2023-11-01", nil},
	{"E012", "Rohan", "Das", "Engineering", "Software Engineer", "Bengaluru", "E003", "male", "2025-02-03", nil},
	{"E013", "Meera", "Krishnan", "Engineering", "Senior Software Engineer", "Bengaluru", "E003", "female", "2022-12-05", nil},
	{"E014", "Omar", "Haddad", "Sales", "Account Executive", "Dubai", "E004", "male", "2023-03-19", nil},
	{"E015", "Layla", "Rahman", "Sales", "Account Executive", "Dubai", "E004", "female", "2024-02-11", nil},
	{"E016", "Yusuf", "Khan", "Sales", "Sales Development Representative", "Dubai", "E004", "male", "2025-01-06", nil},
	{"E017", "Aisha", "Siddiqui", "Sales", "Account Executive", "Dubai", "E004", "female", "2023-08-27", nil},
	{"E018", "Karan", "Malhotra", "Sales", "Sales Development Representative", "Bengaluru", "E004", "male", "2024-10-01", nil},
	{"E019", "Divya", "Menon", "Finance", "Accountant", "Bengaluru", "E005", "female", "2023-04-17", nil},
	{"E020", "Suresh", "Babu", "Finance", "Payroll Specialist", "Bengaluru", "E005", "male", "2022-07-25", nil},
	{"E021", "Pooja", "Shah", "Finance", "Accountant", "Bengaluru", "E005", "female", "2025-06-02", nil},
	{"E022", "Imran", "Sheikh", "People", "Recruiter", "Bengaluru", "E002", "male", "2024-03-04", nil},
	{"E023", "Lakshmi", "Narayan", "People", "HR Executive", "Bengaluru", "E002", "female", "2024-08-19", nil},
	{"E024", "Nikhil", "Gupta", "Engineering", "Software Engineer", "Bengaluru", "E008", "male", "2025-09-01", nil},
	{"E025", "Tara", "Bose", "Engineering", "Software Engineer", "Bengaluru", "E008", "female", "2026-01-12", nil},
}

func seedDemoOrg(ctx context.Context, svcs app.Services, database *db.DB, tenantID, adminID uuid.UUID, password string) error {
	ctx = authz.WithPrincipal(ctx, authz.Principal{UserID: adminID, TenantID: tenantID, Roles: []authz.Role{authz.RoleTenantAdmin}})
	o := svcs.Org

	cal, err := o.CreateHolidayCalendar(ctx, org.HolidayCalendarInput{Name: "India", CountryCode: ptr("IN")})
	if err != nil {
		return err
	}
	for _, h := range []struct {
		date, name string
		optional   bool
	}{
		{"2026-01-26", "Republic Day", false}, {"2026-03-04", "Holi", false}, {"2026-08-15", "Independence Day", false},
		{"2026-10-02", "Gandhi Jayanti", false}, {"2026-10-20", "Diwali", false}, {"2026-12-25", "Christmas", true},
		{"2027-01-26", "Republic Day", false},
	} {
		if _, err := o.CreateHoliday(ctx, cal.ID, org.HolidayInput{Date: civil.MustParse(h.date), Name: h.name, Optional: h.optional}); err != nil {
			return err
		}
	}
	uae, err := o.CreateHolidayCalendar(ctx, org.HolidayCalendarInput{Name: "UAE", CountryCode: ptr("AE")})
	if err != nil {
		return err
	}
	for _, h := range []struct{ date, name string }{{"2026-12-02", "National Day"}, {"2026-12-03", "National Day holiday"}, {"2027-01-01", "New Year's Day"}} {
		if _, err := o.CreateHoliday(ctx, uae.ID, org.HolidayInput{Date: civil.MustParse(h.date), Name: h.name}); err != nil {
			return err
		}
	}

	company, err := o.CreateCompany(ctx, org.CompanyInput{Name: "Demo Company", LegalName: ptr("Demo Company Private Limited"), CountryCode: "IN", CurrencyCode: "INR"})
	if err != nil {
		return err
	}
	// Bengaluru has a location but no geofence radius, so people trying the
	// demo from anywhere can check in; Dubai shows an enforced geofence.
	lat, lng, radius := 12.9716, 77.5946, int32(300)
	blr, err := o.CreateBranch(ctx, org.BranchInput{CompanyID: company.ID, Name: "Bengaluru", Address: ptr("MG Road, Bengaluru"),
		TimeZone: "Asia/Kolkata", HolidayCalendarID: &cal.ID, Latitude: &lat, Longitude: &lng})
	if err != nil {
		return err
	}
	dxbLat, dxbLng := 25.2048, 55.2708
	dxb, err := o.CreateBranch(ctx, org.BranchInput{CompanyID: company.ID, Name: "Dubai", Address: ptr("Business Bay, Dubai"),
		TimeZone: "Asia/Dubai", HolidayCalendarID: &uae.ID, Latitude: &dxbLat, Longitude: &dxbLng, GeofenceRadiusM: &radius})
	if err != nil {
		return err
	}
	branches := map[string]uuid.UUID{"Bengaluru": blr.ID, "Dubai": dxb.ID}
	depts := map[string]uuid.UUID{}
	for _, name := range []string{"Leadership", "People", "Engineering", "Sales", "Finance"} {
		d, err := o.CreateDepartment(ctx, org.DepartmentInput{CompanyID: company.ID, Name: name})
		if err != nil {
			return err
		}
		depts[name] = d.ID
	}
	desigs := map[string]uuid.UUID{}
	for _, p := range append([]demoPerson{{desig: "Chief Executive Officer"}}, demoPeople...) {
		if _, ok := desigs[p.desig]; ok {
			continue
		}
		d, err := o.CreateDesignation(ctx, org.DesignationInput{Name: p.desig})
		if err != nil {
			return err
		}
		desigs[p.desig] = d.ID
	}

	e := svcs.Employees
	undisclosed := "undisclosed"
	ceo, err := e.Create(ctx, employee.Input{EmployeeCode: "E001", FirstName: "Demo", LastName: "Admin", WorkEmail: ptr("admin@demo.ringi.local"),
		Gender: &undisclosed, DateOfJoining: civil.MustParse("2021-01-04"), CompanyID: company.ID, BranchID: &blr.ID,
		DepartmentID: ptrID(depts["Leadership"]), DesignationID: ptrID(desigs["Chief Executive Officer"])})
	if err != nil {
		return err
	}
	if err := e.LinkUser(ctx, ceo.Row.ID, adminID); err != nil {
		return err
	}
	byCode := map[string]uuid.UUID{"E001": ceo.Row.ID}
	for _, p := range demoPeople {
		email := strings.ToLower(p.first) + "@demo.ringi.local"
		g := p.gender
		v, err := e.Create(ctx, employee.Input{EmployeeCode: p.code, FirstName: p.first, LastName: p.last, WorkEmail: &email, Gender: &g,
			DateOfJoining: civil.MustParse(p.joined), CompanyID: company.ID, BranchID: ptrID(branches[p.branch]),
			DepartmentID: ptrID(depts[p.dept]), DesignationID: ptrID(desigs[p.desig]), Manager: ptrID(byCode[p.manager])})
		if err != nil {
			return fmt.Errorf("%s: %w", p.code, err)
		}
		byCode[p.code] = v.Row.ID
	}
	// Logins for everyone (same demo password); the manager role is added
	// automatically for anyone with reports.
	for _, p := range demoPeople {
		roles := append([]authz.Role{authz.RoleEmployee}, p.roles...)
		if _, err := e.CreateAccount(ctx, byCode[p.code], password, roles); err != nil {
			return fmt.Errorf("account %s: %w", p.code, err)
		}
	}
	if err := seedDemoLeave(ctx, svcs, company.ID); err != nil {
		return err
	}
	return seedDemoAttendance(ctx, svcs, database, tenantID, byCode["E018"])
}

// seedDemoAttendance adds shifts, puts one person on a late shift that runs
// past midnight, and writes two weeks of plausible check-ins so the
// attendance screens have something to show.
func seedDemoAttendance(ctx context.Context, svcs app.Services, database *db.DB, tenantID, nightWorker uuid.UUID) error {
	a := svcs.Attendance
	if _, err := a.CreateShift(ctx, attendance.ShiftInput{Name: "General", StartMinute: 9*60 + 30, EndMinute: 18*60 + 30, GraceMinutes: 15,
		HalfDayMinutes: 270, AbsentMinutes: 60, IsDefault: true}); err != nil {
		return fmt.Errorf("general shift: %w", err)
	}
	late, err := a.CreateShift(ctx, attendance.ShiftInput{Name: "US hours", StartMinute: 18*60 + 30, EndMinute: 3*60 + 30, GraceMinutes: 10,
		HalfDayMinutes: 270, AbsentMinutes: 60})
	if err != nil {
		return fmt.Errorf("late shift: %w", err)
	}
	now := clock.System{}.Now()
	from := civil.Of(now).AddDays(-15)
	if _, err := a.Assign(ctx, attendance.RosterInput{EmployeeIDs: []uuid.UUID{nightWorker}, ShiftTypeID: late.ID, From: from}); err != nil {
		return fmt.Errorf("roster: %w", err)
	}
	return database.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT e.id, b.time_zone, coalesce(c.weekly_off_days, '{6,7}')
			FROM employees e JOIN branches b ON b.id = e.branch_id LEFT JOIN holiday_calendars c ON c.id = b.holiday_calendar_id
			WHERE e.status = 'active' ORDER BY e.employee_code`)
		if err != nil {
			return err
		}
		type person struct {
			id  uuid.UUID
			tz  string
			off []int16
		}
		var people []person
		for rows.Next() {
			var p person
			if err := rows.Scan(&p.id, &p.tz, &p.off); err != nil {
				return err
			}
			people = append(people, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		insert := func(emp uuid.UUID, kind string, at time.Time) error {
			_, err := tx.Exec(ctx, `INSERT INTO checkins (id, tenant_id, employee_id, kind, at, source, created_at) VALUES ($1, $2, $3, $4, $5, 'web', $5)`,
				ids.New(), tenantID, emp, kind, at)
			return err
		}
		for i, p := range people {
			loc, err := time.LoadLocation(p.tz)
			if err != nil {
				return err
			}
			start, end := 9*60+30, 18*60+30
			if p.id == nightWorker {
				start, end = 18*60+30, 27*60+30
			}
			for d := from; d.Before(civil.In(now, loc)); d = d.AddDays(1) {
				if slices.Contains(p.off, int16(d.ISOWeekday())) {
					continue
				}
				// Deterministic variety: mostly on time, sometimes late,
				// now and then a short day or a missing day.
				k := (i*7 + d.Day*3) % 23
				if k == 0 {
					continue // absent
				}
				in := start - 12 + (k%9)*3
				if k == 5 || k == 11 {
					in = start + 25 + k
				}
				out := end + (k%5)*6
				if k == 17 {
					out = start + 4*60
				}
				base := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
				inAt, outAt := base.Add(time.Duration(in)*time.Minute), base.Add(time.Duration(out)*time.Minute)
				if inAt.After(now) {
					continue
				}
				if err := insert(p.id, "in", inAt); err != nil {
					return err
				}
				if outAt.Before(now) {
					if err := insert(p.id, "out", outAt); err != nil {
						return err
					}
				}
			}
		}
		_, err = a.RunSince(ctx, tx, -16)
		return err
	})
}

// seedDemoLeave adds leave types and a company-wide policy, then posts this
// year's accruals so balances show straight away.
func seedDemoLeave(ctx context.Context, svcs app.Services, companyID uuid.UUID) error {
	l := svcs.Leave
	two, zero := int32(2), int32(0)
	female := "female"
	types := map[string]uuid.UUID{}
	for _, t := range []leave.TypeInput{
		{Code: "AL", Name: "Annual leave", Paid: true, AllowHalfDay: true, TracksBalance: true},
		{Code: "SL", Name: "Sick leave", Paid: true, AllowHalfDay: true, TracksBalance: true, AttachmentAfterDays: &two},
		{Code: "CL", Name: "Casual leave", Paid: true, AllowHalfDay: true, TracksBalance: true},
		{Code: "UL", Name: "Unpaid leave", Paid: false, AllowHalfDay: true, TracksBalance: false},
		{Code: "ML", Name: "Maternity leave", Paid: true, TracksBalance: false, EligibleGender: &female, MinTenureDays: 80, AttachmentAfterDays: &zero},
	} {
		v, err := l.CreateType(ctx, t)
		if err != nil {
			return fmt.Errorf("leave type %s: %w", t.Code, err)
		}
		types[t.Code] = v.ID
	}
	five, cfMonths := int64(500), int32(3)
	none := int64(0)
	from := civil.MustParse("2026-01-01")
	_, err := l.CreatePolicy(ctx, leave.PolicyInput{
		Name: "Standard",
		Rules: []leave.RuleInput{
			{LeaveTypeID: types["AL"], From: from, Accrual: "monthly", Annual: 1800, ProrateJoiners: true, CarryForwardMax: &five, CarryExpiryMonths: &cfMonths},
			{LeaveTypeID: types["SL"], From: from, Accrual: "yearly", Annual: 1200, ProrateJoiners: true, CarryForwardMax: &none},
			{LeaveTypeID: types["CL"], From: from, Accrual: "yearly", Annual: 600, ProrateJoiners: true, CarryForwardMax: &none},
		},
		Assignments: []leave.AssignmentInput{{Scope: "company", ScopeID: companyID, From: from}},
	})
	if err != nil {
		return fmt.Errorf("leave policy: %w", err)
	}
	_, err = l.AccrueToday(ctx)
	return err
}

func ptr(s string) *string { return &s }
func ptrID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
