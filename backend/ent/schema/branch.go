// Package schema describe las tablas con Ent. Solo alimenta las migraciones: el ejecutable consulta con sqlc.
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Branch es una sucursal. Propietario: módulo branches.
type Branch struct {
	ent.Schema
}

// Annotations fija el nombre de la tabla y sus reglas.
func (Branch) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:  "branches",
			Checks: map[string]string{"branches_name_check": "btrim(name) <> ''"},
		},
	}
}

// Fields declara las columnas.
func (Branch) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.UUID("public_id", uuid.UUID{}).Unique().Annotations(entsql.DefaultExpr("gen_random_uuid()")),
		field.Text("name"),
	}
}
