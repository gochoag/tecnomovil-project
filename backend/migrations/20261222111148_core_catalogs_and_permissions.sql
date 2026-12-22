-- Atlas Community no compara permisos ni datos: por eso van a mano.

-- El historial solo se agrega. Un error se corrige con otra fila.
REVOKE UPDATE, DELETE ON inventory_movements, cash_movements, audit_log FROM tecnomovil_app;

INSERT INTO payment_methods (code, name, kind) VALUES
  ('cash', 'Efectivo', 'cash'),
  ('transfer', 'Transferencia', 'transfer'),
  ('exchange', 'Cambio de producto', 'exchange');

INSERT INTO tax_classes (code, name) VALUES
  ('standard', 'IVA general'),
  ('zero', 'IVA 0 %');

-- Ecuador aplica 15 % desde el 1 de abril de 2024.
INSERT INTO tax_rates (tax_class_id, valid_from, rate)
SELECT id, DATE '2024-04-01', CASE code WHEN 'standard' THEN 0.15 ELSE 0 END
FROM tax_classes;
