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
RETURNING id, public_id, is_owner, password_hash,
  coalesce(temporary_password_expires_at <= now(), false)::boolean AS has_expired_password,
  (temporary_password_expires_at IS NOT NULL)::boolean AS must_change_password;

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

-- El mismo conteo que el de la clave, en sus propias columnas.
-- name: ReservePINAttempt :one
UPDATE employees
SET pin_failed_attempts = CASE WHEN pin_locked_until IS NULL THEN pin_failed_attempts + 1 ELSE 1 END,
  pin_locked_until = CASE WHEN pin_locked_until IS NULL AND pin_failed_attempts + 1 >= sqlc.arg(max_attempts)::integer
    THEN now() + make_interval(mins => sqlc.arg(lock_minutes)::integer) END
WHERE id = sqlc.arg(id) AND is_active AND pin_hash IS NOT NULL AND (pin_locked_until IS NULL OR pin_locked_until <= now())
RETURNING pin_hash::text AS pin_hash;

-- name: AcceptPIN :execrows
UPDATE employees SET pin_failed_attempts = 0, pin_locked_until = NULL
WHERE id = sqlc.arg(id) AND pin_hash = sqlc.arg(pin_hash)::text AND is_active;

-- name: InsertSession :one
INSERT INTO sessions (token_hash, employee_id, device_id, expires_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(employee_id), sqlc.narg(device_id), now() + make_interval(hours => sqlc.arg(valid_hours)::integer))
RETURNING public_id, expires_at;

-- name: FindSession :one
SELECT s.id, s.public_id, s.device_id, e.id AS employee_id, e.public_id AS employee_public_id, e.full_name, e.username, e.is_owner,
  (e.pin_hash IS NOT NULL)::boolean AS has_pin,
  (e.temporary_password_expires_at IS NOT NULL)::boolean AS must_change_password
FROM sessions s
JOIN employees e ON e.id = s.employee_id
WHERE s.token_hash = sqlc.arg(token_hash) AND (s.device_id IS NOT NULL) = sqlc.arg(on_device)::boolean
  AND s.revoked_at IS NULL AND s.expires_at > now() AND e.is_active;

-- Solo la abre la clave: una vigente dice que la persona ingresó con ella en este equipo hace menos de 12 horas.
-- name: FindResumableSession :one
SELECT s.id, e.id AS employee_id, e.public_id AS employee_public_id, e.is_owner
FROM sessions s
JOIN employees e ON e.id = s.employee_id
WHERE s.device_id = sqlc.arg(device_id)::bigint AND e.username = sqlc.arg(username)
  AND s.revoked_at IS NULL AND s.expires_at > now() AND e.is_active AND e.pin_hash IS NOT NULL;

-- El vencimiento no cambia: el PIN no alarga las 12 horas.
-- name: ResumeSession :one
UPDATE sessions SET token_hash = $2, last_used_at = now()
WHERE id = $1 AND revoked_at IS NULL AND expires_at > now()
RETURNING public_id, expires_at;

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL;

-- name: RevokeSessionsExcept :exec
UPDATE sessions SET revoked_at = now()
WHERE employee_id = sqlc.arg(employee_id) AND id <> sqlc.arg(kept_id) AND revoked_at IS NULL;

-- Sin persona, las de todos.
-- name: RevokeDeviceSessions :exec
UPDATE sessions SET revoked_at = now()
WHERE device_id = sqlc.arg(device_id)::bigint AND revoked_at IS NULL
  AND employee_id = coalesce(sqlc.narg(employee_id), employee_id);

-- Un puesto desactivado no da permisos.
-- name: ListAssignments :many
SELECT eb.branch_id, r.name AS role_name,
  ARRAY(SELECT rp.permission_code FROM role_permissions rp WHERE rp.role_id = r.id AND r.is_active ORDER BY 1)::text[] AS permissions
FROM employee_branches eb
JOIN roles r ON r.id = eb.role_id
WHERE eb.employee_id = $1;

-- name: ListPermissions :many
SELECT code FROM permissions ORDER BY code;
