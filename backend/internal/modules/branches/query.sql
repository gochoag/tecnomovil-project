-- name: ListBranches :many
SELECT id, public_id, name, is_active
FROM branches
ORDER BY name, id;
