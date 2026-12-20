-- name: CreateEmployee :one
INSERT INTO employees (
    id, tenant_id, employee_code, first_name, last_name, legal_name, work_email, personal_email, phone,
    date_of_birth, gender, date_of_joining, date_of_leaving, employment_type, status,
    company_id, branch_id, department_id, designation_id, manager_id, created_at, updated_at
) VALUES (
    @id, @tenant_id, @employee_code, @first_name, @last_name, sqlc.narg('legal_name'), sqlc.narg('work_email'),
    sqlc.narg('personal_email'), sqlc.narg('phone'), sqlc.narg('date_of_birth'), sqlc.narg('gender'),
    @date_of_joining, sqlc.narg('date_of_leaving'), @employment_type, @status,
    @company_id, sqlc.narg('branch_id'), sqlc.narg('department_id'), sqlc.narg('designation_id'),
    sqlc.narg('manager_id'), @now, @now
) RETURNING *;

-- name: UpdateEmployee :one
UPDATE employees SET
    employee_code = @employee_code, first_name = @first_name, last_name = @last_name,
    legal_name = sqlc.narg('legal_name'), work_email = sqlc.narg('work_email'),
    personal_email = sqlc.narg('personal_email'), phone = sqlc.narg('phone'),
    date_of_birth = sqlc.narg('date_of_birth'), gender = sqlc.narg('gender'),
    date_of_joining = @date_of_joining, date_of_leaving = sqlc.narg('date_of_leaving'),
    employment_type = @employment_type, status = @status, company_id = @company_id,
    branch_id = sqlc.narg('branch_id'), department_id = sqlc.narg('department_id'),
    designation_id = sqlc.narg('designation_id'), manager_id = sqlc.narg('manager_id'), updated_at = @now
WHERE id = @id
RETURNING *;

-- name: SetEmployeeManager :exec
UPDATE employees SET manager_id = sqlc.narg('manager_id'), updated_at = @now WHERE id = @id;

-- name: GetEmployee :one
SELECT * FROM employees WHERE id = @id;

-- name: GetEmployeeForUpdate :one
SELECT * FROM employees WHERE id = @id FOR UPDATE;

-- name: GetEmployeeByUser :one
SELECT * FROM employees WHERE user_id = @user_id;

-- name: GetEmployeesByIDs :many
SELECT * FROM employees WHERE id = ANY(@ids::uuid[]);

-- name: ListEmployees :many
SELECT * FROM employees
WHERE (sqlc.narg('ids')::uuid[] IS NULL OR id = ANY(sqlc.narg('ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('company_id')::uuid IS NULL OR company_id = sqlc.narg('company_id'))
  AND (sqlc.narg('department_id')::uuid IS NULL OR department_id = sqlc.narg('department_id'))
  AND (sqlc.narg('branch_id')::uuid IS NULL OR branch_id = sqlc.narg('branch_id'))
  AND (sqlc.narg('manager_id')::uuid IS NULL OR manager_id = sqlc.narg('manager_id'))
  AND (sqlc.narg('q')::text IS NULL
       OR lower(first_name || ' ' || last_name) LIKE '%' || lower(sqlc.narg('q')) || '%'
       OR lower(employee_code) = lower(sqlc.narg('q'))
       OR work_email LIKE '%' || lower(sqlc.narg('q')) || '%')
  AND (sqlc.narg('after_id')::uuid IS NULL
       OR (lower(first_name || ' ' || last_name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(first_name || ' ' || last_name), id
LIMIT @row_limit;

-- name: ListAllEmployeeCodes :many
SELECT id, employee_code, work_email FROM employees;

-- name: ReportTreeIDs :many
-- Every direct and indirect report of root (excluding root).
WITH RECURSIVE tree(id) AS (
    SELECT e.id FROM employees e WHERE e.manager_id = @root_id
    UNION
    SELECT e.id FROM employees e JOIN tree t ON e.manager_id = t.id
)
SELECT id FROM tree;

-- name: IsInReportTree :one
WITH RECURSIVE chain(id, manager_id) AS (
    SELECT e.id, e.manager_id FROM employees e WHERE e.id = @employee_id
    UNION
    SELECT e.id, e.manager_id FROM employees e JOIN chain c ON e.id = c.manager_id
)
SELECT EXISTS (SELECT 1 FROM chain c WHERE c.manager_id = sqlc.arg(ancestor_id)::uuid)::boolean;

-- name: ManagerChain :many
-- Managers above an employee, nearest first (level 1 = direct manager).
WITH RECURSIVE chain(id, manager_id, level) AS (
    SELECT e.id, e.manager_id, 0 FROM employees e WHERE e.id = @employee_id
    UNION ALL
    SELECT e.id, e.manager_id, c.level + 1 FROM employees e JOIN chain c ON e.id = c.manager_id
    WHERE c.level < 50
)
SELECT c.id, c.level, e.user_id FROM chain c JOIN employees e ON e.id = c.id WHERE c.level > 0 ORDER BY c.level;

-- name: SetEmployeeUser :exec
UPDATE employees SET user_id = @user_id, updated_at = @now WHERE id = @id;

-- name: UpdateMyContactInfo :one
UPDATE employees SET phone = sqlc.narg('phone'), personal_email = sqlc.narg('personal_email'), updated_at = @now
WHERE id = @id RETURNING *;

-- name: SetLegalName :exec
UPDATE employees SET legal_name = @legal_name, updated_at = @now WHERE id = @id;

-- name: CountDirectReports :one
SELECT count(*) FROM employees WHERE manager_id = @manager_id AND status = 'active';

-- name: DirectReportIDs :many
SELECT id FROM employees WHERE manager_id = @manager_id AND status = 'active' ORDER BY id;
