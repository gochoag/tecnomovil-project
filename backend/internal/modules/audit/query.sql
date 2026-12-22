-- name: InsertEntry :exec
INSERT INTO audit_log (employee_id, device_id, branch_id, action, entity_type, entity_public_id, outcome, reason, changes, correlation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);
