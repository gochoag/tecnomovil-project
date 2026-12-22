-- name: ListBranches :many
SELECT id, public_id, name, is_active
FROM branches
ORDER BY name, id;

-- name: FindBranch :one
SELECT id, public_id, name, is_active
FROM branches
WHERE public_id = $1;

-- Nace con sus dos zonas en la misma sentencia.
-- name: InsertBranch :one
WITH branch AS (
  INSERT INTO branches (name) VALUES ($1)
  RETURNING id, public_id, name, is_active
), locations AS (
  INSERT INTO stock_locations (branch_id, kind)
  SELECT branch.id, zone.kind FROM branch, (VALUES ('sellable'), ('inspection')) AS zone (kind)
)
SELECT id, public_id, name, is_active FROM branch;

-- name: UpdateBranch :one
UPDATE branches
SET name = coalesce(sqlc.narg(name), name), is_active = coalesce(sqlc.narg(is_active), is_active)
WHERE id = sqlc.arg(id)
RETURNING id, public_id, name, is_active;

-- Dos altas a la vez no calculan el mismo código. La siguiente sentencia ya ve el de quien tenía el turno.
-- name: LockDeviceCodes :exec
SELECT pg_advisory_xact_lock(hashtext('devices.code'));

-- name: InsertDevice :one
INSERT INTO devices (branch_id, code, name, platform, credential_hash)
SELECT sqlc.arg(branch_id), 'P' || (coalesce(max(substring(code FROM '^P([0-9]{1,5})$')::integer), 0) + 1),
  sqlc.arg(name), sqlc.arg(platform), sqlc.arg(credential_hash)
FROM devices
RETURNING public_id;

-- name: ListDevices :many
SELECT * FROM devices ORDER BY id;

-- name: FindDevice :one
SELECT * FROM devices WHERE id = $1;

-- name: FindDeviceByCredential :one
SELECT * FROM devices WHERE credential_hash = $1;

-- NO KEY: con FOR UPDATE chocaría con la clave foránea de la auditoría de quien cierra su sesión a la vez.
-- name: LockDevice :one
SELECT * FROM devices WHERE public_id = $1 FOR NO KEY UPDATE;

-- Retiene la fila: quien lo bloquea a la vez espera y cierra también la sesión que se está abriendo.
-- name: UseDevice :one
UPDATE devices SET last_seen_at = now()
WHERE id = $1 AND status = 'active'
RETURNING branch_id;

-- name: UpdateDevice :exec
UPDATE devices SET status = $2, branch_id = $3
WHERE id = $1;
