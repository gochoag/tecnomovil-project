// Package token genera los secretos al azar que identifican una sesión o un equipo.
package token

import (
	"crypto/rand"
	"crypto/sha256"
)

// New devuelve un secreto y su huella. La base solo guarda la huella.
func New() (string, []byte) {
	secret := rand.Text()
	return secret, Hash(secret)
}

// Hash devuelve la huella de un secreto. Tiene 130 bits al azar: basta SHA-256, sin el coste de la huella de una clave.
func Hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
