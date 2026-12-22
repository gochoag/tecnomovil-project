-- name: InsertEntry :exec
INSERT INTO audit_log (employee_id, action, entity_type, entity_public_id, outcome, reason, correlation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7);
