-- A mano: bloquear un equipo perdido, y el puesto inicial que puede hacerlo.
INSERT INTO "permissions" ("code") VALUES ('device.revoke');
INSERT INTO "role_permissions" ("role_id", "permission_code") SELECT "id", 'device.revoke' FROM "roles" WHERE "code" = 'cashier';
