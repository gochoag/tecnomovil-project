-- La API y el trabajador usan tecnomovil_app: opera los datos, sin DDL.
-- En desarrollo lo crea deploy/deploy-dev/postgres/init.sql y en el VPS el administrador, con su clave.
-- Aquí solo se crea en la base desechable con la que Atlas compara el modelo.
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tecnomovil_app') THEN
    CREATE ROLE tecnomovil_app NOLOGIN;
  END IF;
END
$$;

GRANT USAGE ON SCHEMA public TO tecnomovil_app;
-- Alcanza a las tablas de las migraciones siguientes. Las de solo inserción, como auditoría, deben revocar lo que sobre.
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO tecnomovil_app;
