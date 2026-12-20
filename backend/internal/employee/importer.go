package employee

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/employee/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// MaxImportRows bounds one import.
const MaxImportRows = 5000

// ImportError describes one problem in an import file.
type ImportError struct {
	Row     int
	Field   string
	Code    string
	Message string
}

// ImportResult reports an import.
type ImportResult struct {
	DryRun    bool
	TotalRows int
	Created   int
	Errors    []ImportError
}

var importColumns = []string{"employee_code", "first_name", "last_name", "work_email", "date_of_joining", "company", "branch",
	"department", "designation", "manager_code", "employment_type", "phone", "date_of_birth", "gender"}

var requiredColumns = []string{"employee_code", "first_name", "date_of_joining", "company"}

var (
	employmentTypes = map[string]bool{"full_time": true, "part_time": true, "contract": true, "intern": true}
	genders         = map[string]bool{"female": true, "male": true, "non_binary": true, "undisclosed": true}
)

// errRollback aborts the import transaction without failing the request.
var errRollback = errors.New("rollback import")

type importRow struct {
	line        int
	in          Input
	managerCode string
}

// Import creates employees from CSV, all or nothing.
func (s *Service) Import(ctx context.Context, r io.Reader, dryRun bool) (res ImportResult, err error) {
	res = ImportResult{DryRun: dryRun, Errors: []ImportError{}}
	records, err := readCSV(r)
	if err != nil {
		return res, err
	}
	header, data := records[0], records[1:]
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))] = i
	}
	for _, c := range requiredColumns {
		if _, ok := col[c]; !ok {
			res.Errors = append(res.Errors, ImportError{Row: 0, Field: c, Code: "missing_column"})
		}
	}
	res.TotalRows = len(data)
	if len(res.Errors) > 0 {
		return res, nil
	}
	if len(data) > MaxImportRows {
		return res, problem.New(http.StatusRequestEntityTooLarge, "too_many_rows", "Import at most 5000 rows at a time")
	}

	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		rows := s.parseRows(ctx, tx, q, data, col, &res)
		if len(res.Errors) > 0 {
			return errRollback
		}
		byCode := map[string]uuid.UUID{}
		existing, err := q.ListAllEmployeeCodes(ctx)
		if err != nil {
			return err
		}
		for _, e := range existing {
			byCode[strings.ToLower(e.EmployeeCode)] = e.ID
		}
		created := map[int]uuid.UUID{}
		for _, row := range rows {
			e, err := s.insertQuiet(ctx, tx, row.in)
			if err != nil {
				res.Errors = append(res.Errors, rowError(row.line, err))
				continue
			}
			created[row.line] = e.ID
			byCode[strings.ToLower(row.in.EmployeeCode)] = e.ID
		}
		if len(res.Errors) > 0 {
			return errRollback
		}
		now := s.clock.Now()
		for _, row := range rows {
			if row.managerCode == "" {
				continue
			}
			mgr, ok := byCode[strings.ToLower(row.managerCode)]
			if !ok {
				res.Errors = append(res.Errors, ImportError{Row: row.line, Field: "manager_code", Code: "not_found"})
				continue
			}
			if err := q.SetEmployeeManager(ctx, store.SetEmployeeManagerParams{ID: created[row.line], ManagerID: &mgr, Now: now}); err != nil {
				res.Errors = append(res.Errors, rowError(row.line, mapErr(err)))
				return errRollback // a failed statement aborts the transaction
			}
			if err := s.grantManager(ctx, tx, q, &mgr); err != nil {
				return err
			}
		}
		if len(res.Errors) > 0 {
			return errRollback
		}
		res.Created = len(created)
		if dryRun {
			return errRollback
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "employee.imported", EntityType: "employee_import", EntityID: v.UserID,
			Data: map[string]any{"created": res.Created}})
	})
	if errors.Is(err, errRollback) {
		err = nil
		if len(res.Errors) > 0 {
			res.Created = 0
		}
	}
	return res, err
}

func readCSV(r io.Reader) ([][]string, error) {
	cr := csv.NewReader(io.LimitReader(r, 10<<20))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	records, err := cr.ReadAll()
	if err != nil {
		return nil, problem.New(http.StatusBadRequest, "invalid_csv", "The file is not valid CSV").WithDetail(err.Error())
	}
	if len(records) == 0 {
		return nil, problem.New(http.StatusBadRequest, "empty_csv", "The file is empty")
	}
	return records, nil
}

// insertQuiet inserts inside a savepoint so one bad row does not abort the
// transaction, letting the report list every row's problems.
func (s *Service) insertQuiet(ctx context.Context, tx pgx.Tx, in Input) (store.Employee, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return store.Employee{}, err
	}
	e, err := s.insertRow(ctx, sp, store.New(sp), in)
	if err != nil {
		_ = sp.Rollback(ctx)
		return e, err
	}
	return e, sp.Commit(ctx)
}

func (s *Service) insertRow(ctx context.Context, tx pgx.Tx, q *store.Queries, in Input) (store.Employee, error) {
	in.Manager = nil // set in a second pass once every row exists
	return s.insert(ctx, tx, q, in)
}

func rowError(line int, err error) ImportError {
	var p *problem.Error
	if errors.As(err, &p) {
		if len(p.Fields) > 0 {
			return ImportError{Row: line, Field: p.Fields[0].Field, Code: p.Fields[0].Code}
		}
		field := ""
		switch p.Code {
		case "employee_code_taken":
			field = "employee_code"
		case "work_email_taken":
			field = "work_email"
		}
		return ImportError{Row: line, Field: field, Code: p.Code}
	}
	return ImportError{Row: line, Code: "invalid"}
}

func (s *Service) parseRows(ctx context.Context, tx pgx.Tx, q *store.Queries, data [][]string, col map[string]int, res *ImportResult) []importRow {
	cat, err := s.org.Catalog(ctx, tx)
	if err != nil {
		res.Errors = append(res.Errors, ImportError{Row: 0, Code: "internal_error"})
		return nil
	}
	today := s.today()
	seenCode, seenEmail := map[string]int{}, map[string]int{}
	rows := make([]importRow, 0, len(data))
	for i, rec := range data {
		line := i + 1
		get := func(name string) string {
			if idx, ok := col[name]; ok && idx < len(rec) {
				return strings.TrimSpace(rec[idx])
			}
			return ""
		}
		fail := func(field, code string) {
			res.Errors = append(res.Errors, ImportError{Row: line, Field: field, Code: code})
		}
		before := len(res.Errors)
		in := Input{EmployeeCode: get("employee_code"), FirstName: get("first_name"), LastName: get("last_name"),
			EmploymentType: get("employment_type"), Status: "active"}
		opt := func(name string) *string {
			if v := get(name); v != "" {
				return &v
			}
			return nil
		}
		in.WorkEmail, in.Phone = opt("work_email"), opt("phone")
		if d, err := civil.Parse(get("date_of_joining")); err != nil {
			fail("date_of_joining", "invalid_date")
		} else {
			in.DateOfJoining = d
		}
		if v := get("date_of_birth"); v != "" {
			if d, err := civil.Parse(v); err != nil {
				fail("date_of_birth", "invalid_date")
			} else {
				in.DateOfBirth = &d
			}
		}
		if g := strings.ToLower(get("gender")); g != "" {
			if !genders[g] {
				fail("gender", "invalid")
			}
			in.Gender = &g
		}
		in.EmploymentType = strings.ToLower(in.EmploymentType)
		if in.EmploymentType != "" && !employmentTypes[in.EmploymentType] {
			fail("employment_type", "invalid")
		}
		companyID, ok := cat.CompanyByName(get("company"))
		if !ok {
			fail("company", "not_found")
		}
		in.CompanyID = companyID
		resolve := func(field string, find func(string) (uuid.UUID, bool)) *uuid.UUID {
			name := get(field)
			if name == "" {
				return nil
			}
			id, ok := find(name)
			if !ok {
				fail(field, "not_found")
				return nil
			}
			return &id
		}
		if ok {
			in.BranchID = resolve("branch", func(n string) (uuid.UUID, bool) { return cat.BranchByName(companyID, n) })
			in.DepartmentID = resolve("department", func(n string) (uuid.UUID, bool) { return cat.DepartmentByName(companyID, n) })
		}
		in.DesignationID = resolve("designation", cat.DesignationByName)
		if err := in.normalize(today); err != nil {
			var p *problem.Error
			if errors.As(err, &p) {
				for _, f := range p.Fields {
					fail(f.Field, f.Code)
				}
			}
		}
		code := strings.ToLower(in.EmployeeCode)
		if _, dup := seenCode[code]; dup && code != "" {
			fail("employee_code", "duplicate_in_file")
		}
		seenCode[code] = line
		if in.WorkEmail != nil {
			if _, dup := seenEmail[*in.WorkEmail]; dup {
				fail("work_email", "duplicate_in_file")
			}
			seenEmail[*in.WorkEmail] = line
		}
		mc := get("manager_code")
		if strings.EqualFold(mc, in.EmployeeCode) && mc != "" {
			fail("manager_code", "self")
		}
		if len(res.Errors) == before {
			rows = append(rows, importRow{line: line, in: in, managerCode: mc})
		}
	}
	return rows
}

// ImportTemplate is the CSV header row clients can offer for download.
func ImportTemplate() string { return strings.Join(importColumns, ",") + "\n" }
