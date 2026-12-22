// Package correlation da a cada petición un identificador común para la respuesta, los logs y la auditoría.
package correlation

import (
	"context"

	"github.com/google/uuid"
)

type key struct{}

// Start devuelve un contexto con un identificador nuevo.
func Start(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, uuid.New())
}

// ID devuelve el identificador, o uuid.Nil fuera de una petición.
func ID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(key{}).(uuid.UUID)
	return id
}
