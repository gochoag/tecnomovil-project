-- Roles y base de desarrollo. Lo ejecuta el PostgreSQL de Docker al crearse;
-- con PostgreSQL local: psql -U postgres -f deploy/deploy-dev/postgres/init.sql
-- Claves solo para el equipo de cada dev. Nunca se usan en el VPS.
CREATE ROLE tecnomovil_owner LOGIN PASSWORD 'tecnomovil';
CREATE ROLE tecnomovil_app LOGIN PASSWORD 'tecnomovil';
CREATE DATABASE tecnomovil OWNER tecnomovil_owner;
