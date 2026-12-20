-- name: InsertLedger :execrows
-- Job-posted entries carry a period; repeating one is a no-op.
INSERT INTO leave_ledger (id, tenant_id, employee_id, leave_type_id, entry_date, kind, amount, period, leave_request_id, note, created_by, created_at)
VALUES (@id, @tenant_id, @employee_id, @leave_type_id, @entry_date, @kind, @amount, sqlc.narg('period'), sqlc.narg('leave_request_id'), sqlc.narg('note'), sqlc.narg('created_by'), @now)
ON CONFLICT (tenant_id, employee_id, leave_type_id, period) WHERE period IS NOT NULL DO NOTHING;

-- name: GetLedgerEntry :one
SELECT * FROM leave_ledger WHERE id = @id;

-- name: BalancesOn :many
SELECT leave_type_id, sum(amount)::bigint AS balance FROM leave_ledger
WHERE employee_id = @employee_id AND entry_date <= sqlc.arg(on_date)::date
GROUP BY leave_type_id;

-- name: TotalBalance :one
-- Every entry, including leave already approved for future dates.
SELECT coalesce(sum(amount), 0)::bigint FROM leave_ledger WHERE employee_id = @employee_id AND leave_type_id = @leave_type_id;

-- name: BalanceOn :one
SELECT coalesce(sum(amount), 0)::bigint FROM leave_ledger
WHERE employee_id = @employee_id AND leave_type_id = @leave_type_id AND entry_date <= sqlc.arg(on_date)::date;

-- name: SumsBetween :many
-- Per type and kind within [from, to], for "accrued / taken this year".
SELECT leave_type_id, kind, sum(amount)::bigint AS total FROM leave_ledger
WHERE employee_id = @employee_id AND entry_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date
GROUP BY leave_type_id, kind;

-- name: TakenBetween :one
SELECT coalesce(sum(amount), 0)::bigint FROM leave_ledger
WHERE employee_id = @employee_id AND leave_type_id = @leave_type_id AND kind IN ('taken', 'taken_reversal')
  AND entry_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date;

-- name: PostedPeriods :many
SELECT leave_type_id, period FROM leave_ledger
WHERE employee_id = @employee_id AND period LIKE sqlc.arg(prefix)::text || '%';

-- name: ListLedger :many
SELECT * FROM leave_ledger
WHERE employee_id = @employee_id
  AND (sqlc.narg('leave_type_id')::uuid IS NULL OR leave_type_id = sqlc.narg('leave_type_id'))
  AND (sqlc.narg('after_date')::date IS NULL OR (entry_date, id) < (sqlc.narg('after_date')::date, sqlc.narg('after_id')::uuid))
ORDER BY entry_date DESC, id DESC
LIMIT @row_limit;
