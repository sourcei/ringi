-- name: ListAddresses :many
SELECT * FROM employee_contacts WHERE employee_id = @employee_id ORDER BY kind;

-- name: DeleteAddresses :exec
DELETE FROM employee_contacts WHERE employee_id = @employee_id;

-- name: InsertAddress :exec
INSERT INTO employee_contacts (id, tenant_id, employee_id, kind, line1, line2, city, state, postal_code, country_code, updated_at)
VALUES (@id, @tenant_id, @employee_id, @kind, @line1, sqlc.narg('line2'), @city, sqlc.narg('state'), sqlc.narg('postal_code'), @country_code, @now);

-- name: ListEmergencyContacts :many
SELECT * FROM emergency_contacts WHERE employee_id = @employee_id ORDER BY created_at, id;

-- name: DeleteEmergencyContacts :exec
DELETE FROM emergency_contacts WHERE employee_id = @employee_id;

-- name: InsertEmergencyContact :exec
INSERT INTO emergency_contacts (id, tenant_id, employee_id, name, relationship, phone, email, created_at)
VALUES (@id, @tenant_id, @employee_id, @name, @relationship, @phone, sqlc.narg('email'), @now);

-- name: GetBankAccount :one
SELECT * FROM employee_bank_accounts WHERE employee_id = @employee_id;

-- name: UpsertBankAccount :exec
INSERT INTO employee_bank_accounts (id, tenant_id, employee_id, account_holder_name, bank_name, account_number_enc,
    account_number_last4, routing_type, routing_code_enc, updated_at)
VALUES (@id, @tenant_id, @employee_id, @account_holder_name, @bank_name, @account_number_enc,
    @account_number_last4, @routing_type, @routing_code_enc, @now)
ON CONFLICT (employee_id) DO UPDATE SET
    account_holder_name = EXCLUDED.account_holder_name, bank_name = EXCLUDED.bank_name,
    account_number_enc = EXCLUDED.account_number_enc, account_number_last4 = EXCLUDED.account_number_last4,
    routing_type = EXCLUDED.routing_type, routing_code_enc = EXCLUDED.routing_code_enc, updated_at = EXCLUDED.updated_at;

-- name: ListGovernmentIDs :many
SELECT * FROM employee_government_ids WHERE employee_id = @employee_id ORDER BY id_type;

-- name: UpsertGovernmentID :exec
INSERT INTO employee_government_ids (id, tenant_id, employee_id, id_type, number_enc, last4, expires_on, updated_at)
VALUES (@id, @tenant_id, @employee_id, @id_type, @number_enc, @last4, sqlc.narg('expires_on'), @now)
ON CONFLICT (employee_id, id_type) DO UPDATE SET
    number_enc = EXCLUDED.number_enc, last4 = EXCLUDED.last4, expires_on = EXCLUDED.expires_on, updated_at = EXCLUDED.updated_at;

-- name: CreateChangeRequest :one
INSERT INTO profile_change_requests (id, tenant_id, employee_id, requested_by, kind, payload_enc, summary, status, created_at)
VALUES (@id, @tenant_id, @employee_id, @requested_by, @kind, @payload_enc, @summary, 'pending', @now)
RETURNING *;

-- name: GetChangeRequestForUpdate :one
SELECT * FROM profile_change_requests WHERE id = @id FOR UPDATE;

-- name: ListChangeRequestsForEmployee :many
SELECT * FROM profile_change_requests WHERE employee_id = @employee_id ORDER BY created_at DESC;

-- name: ListChangeRequests :many
SELECT * FROM profile_change_requests
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at
LIMIT 500;

-- name: DecideChangeRequest :one
UPDATE profile_change_requests
SET status = @status, decided_by = sqlc.narg('decided_by'), decided_at = sqlc.arg(now)::timestamptz, decision_note = sqlc.narg('decision_note')
WHERE id = @id AND status = 'pending'
RETURNING *;

-- name: CountPendingChangeRequests :one
SELECT count(*) FROM profile_change_requests WHERE employee_id = @employee_id AND kind = @kind AND status = 'pending';
