-- name: ListBranches :many
SELECT public_id, name
FROM branches
ORDER BY name, id;
