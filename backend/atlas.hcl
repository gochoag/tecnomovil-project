# Compara el DDL de ent/schema con migrations/ en un PostgreSQL desechable de Docker (task migrate:diff).
env "diff" {
  src = "file://tmp/schema.sql"
  dev = "docker://postgres/17.12-alpine/dev?search_path=public"
  migration {
    dir = "file://migrations"
  }
  format {
    migrate {
      diff = "{{ sql . \"  \" }}"
    }
  }
}

# Aplica las migraciones, en desarrollo y en el VPS.
env "apply" {
  url = getenv("MIGRATIONS_DATABASE_URL")
  migration {
    dir = "file://migrations"
  }
}
