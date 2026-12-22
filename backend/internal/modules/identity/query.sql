-- name: InsertOwner :one
INSERT INTO employees (full_name, username, email, password_hash, is_owner)
VALUES ($1, $2, $3, $4, true)
RETURNING id, public_id;

-- El intento se cuenta antes de comprobar la clave: una ráfaga simultánea no prueba más de las permitidas.
-- name: ReservePasswordAttempt :one
UPDATE employees
SET failed_attempts = CASE WHEN locked_until IS NULL THEN failed_attempts + 1 ELSE 1 END,
  locked_until = CASE WHEN locked_until IS NULL AND failed_attempts + 1 >= sqlc.arg(max_attempts)::integer
    THEN now() + make_interval(mins => sqlc.arg(lock_minutes)::integer) END
WHERE username = sqlc.arg(username) AND is_active AND (locked_until IS NULL OR locked_until <= now())
RETURNING id, public_id, password_hash,
  coalesce(temporary_password_expires_at <= now(), false)::boolean AS has_expired_password;

-- Exigir la huella comprobada descarta la clave que otra transacción cambió mientras tanto.
-- name: AcceptPassword :execrows
UPDATE employees SET failed_attempts = 0, locked_until = NULL
WHERE id = $1 AND password_hash = $2 AND is_active;

-- name: ChangePassword :execrows
UPDATE employees
SET password_hash = sqlc.arg(new_hash), temporary_password_expires_at = NULL, failed_attempts = 0, locked_until = NULL
WHERE id = sqlc.arg(id) AND password_hash = sqlc.arg(current_hash) AND is_active;

-- name: ChangePIN :execrows
UPDATE employees
SET pin_hash = sqlc.arg(pin_hash)::text, pin_failed_attempts = 0, pin_locked_until = NULL, failed_attempts = 0, locked_until = NULL
WHERE id = sqlc.arg(id) AND password_hash = sqlc.arg(current_hash) AND is_active;

-- name: SetTemporaryPassword :one
UPDATE employees
SET password_hash = sqlc.arg(new_hash), temporary_password_expires_at = now() + make_interval(hours => sqlc.arg(valid_hours)::integer),
  failed_attempts = 0, locked_until = NULL
WHERE username = sqlc.arg(username) AND is_active
RETURNING id, public_id;

-- name: InsertWebSession :one
INSERT INTO sessions (token_hash, employee_id, expires_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(employee_id), now() + make_interval(days => sqlc.arg(valid_days)::integer))
RETURNING public_id, expires_at;

-- name: FindWebSession :one
SELECT s.id, s.public_id, e.id AS employee_id, e.public_id AS employee_public_id, e.full_name, e.username, e.is_owner,
  (e.pin_hash IS NOT NULL)::boolean AS has_pin,
  (e.temporary_password_expires_at IS NOT NULL)::boolean AS must_change_password
FROM sessions s
JOIN employees e ON e.id = s.employee_id
WHERE s.token_hash = $1 AND s.device_id IS NULL AND s.revoked_at IS NULL AND s.expires_at > now() AND e.is_active;

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL;

-- name: RevokeSessionsExcept :exec
UPDATE sessions SET revoked_at = now()
WHERE employee_id = sqlc.arg(employee_id) AND id <> sqlc.arg(kept_id) AND revoked_at IS NULL;

-- name: ListAssignments :many
SELECT eb.branch_id, r.name AS role_name
FROM employee_branches eb
JOIN roles r ON r.id = eb.role_id
WHERE eb.employee_id = $1;
