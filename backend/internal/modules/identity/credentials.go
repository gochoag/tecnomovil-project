package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
)

const (
	maxAttempts            = 5
	lockMinutes            = 15
	temporaryPasswordHours = 24
)

var (
	ErrWeakPassword  = errors.New("la clave debe tener entre 10 y 128 caracteres")
	ErrWeakPIN       = errors.New("el PIN son 4 números, sin repetir uno solo ni ponerlos en orden")
	ErrWrongPassword = errors.New("la clave no es correcta")
	// ErrNoAttempts también es la respuesta a un usuario que no existe o está de baja.
	ErrNoAttempts = errors.New("demasiados intentos fallidos")
)

// Hash es la huella Argon2id de una clave o de un PIN. Lo que se guarda en lugar del secreto.
type Hash string

// Parámetros mínimos que recomienda OWASP. Cambiarlos no invalida las huellas guardadas: cada una lleva los suyos.
const (
	argonMemory  = 19 * 1024 // KiB
	argonTime    = 2
	argonThreads = 1
)

// Cada huella ocupa 19 MiB: sin límite, una ráfaga de ingresos agotaría la memoria del servidor.
var hashing = make(chan struct{}, 4)

func derive(ctx context.Context, secret string, salt []byte, memory, time uint32, threads uint8) ([]byte, error) {
	select {
	case hashing <- struct{}{}:
		defer func() { <-hashing }()
		return argon2.IDKey([]byte(secret), salt, time, memory, threads, 32), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newHash(ctx context.Context, secret string) (Hash, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := derive(ctx, secret, salt, argonMemory, argonTime, argonThreads)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding
	return Hash(fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))), nil
}

func (h Hash) matches(ctx context.Context, secret string) (bool, error) {
	var version int
	var memory, time uint32
	var threads uint8
	var encoded string
	if _, err := fmt.Sscanf(string(h), "$argon2id$v=%d$m=%d,t=%d,p=%d$%s", &version, &memory, &time, &threads, &encoded); err != nil {
		return false, fmt.Errorf("huella con otro formato: %w", err)
	}
	encodedSalt, encodedKey, _ := strings.Cut(encoded, "$")
	salt, saltErr := base64.RawStdEncoding.DecodeString(encodedSalt)
	want, keyErr := base64.RawStdEncoding.DecodeString(encodedKey)
	if err := errors.Join(saltErr, keyErr); err != nil {
		return false, fmt.Errorf("huella con otro formato: %w", err)
	}
	got, err := derive(ctx, secret, salt, memory, time, threads)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1, err
}

// HashPassword valida una clave nueva y devuelve su huella.
func HashPassword(ctx context.Context, password string) (Hash, error) {
	if n := utf8.RuneCountInString(password); n < 10 || n > 128 {
		return "", ErrWeakPassword
	}
	return newHash(ctx, password)
}

// HashPIN valida un PIN nuevo y devuelve su huella.
func HashPIN(ctx context.Context, pin string) (Hash, error) {
	if len(pin) != 4 || strings.Trim(pin, "0123456789") != "" ||
		strings.Contains("0123456789", pin) || strings.Contains("9876543210", pin) || strings.Count(pin, pin[:1]) == 4 {
		return "", ErrWeakPIN
	}
	return newHash(ctx, pin)
}

// Attempt es un intento contado contra una persona. Solo el de una clave correcta sirve para cambiar algo.
type Attempt struct {
	EmployeeID       int64
	EmployeePublicID uuid.UUID
	accepted         Hash
}

// CheckPassword cuenta un intento y comprueba la clave. Con ErrWrongPassword, el Attempt dice de quién era.
// El contador vuelve a cero con la operación que usa el Attempt.
func (s *Service) CheckPassword(ctx context.Context, username, password string) (Attempt, error) {
	username = normalizeUsername(username)
	var row store.ReservePasswordAttemptRow
	err := pgx.ErrNoRows
	if usernameRe.MatchString(username) {
		row, err = s.queries.ReservePasswordAttempt(ctx, store.ReservePasswordAttemptParams{
			Username: username, MaxAttempts: maxAttempts, LockMinutes: lockMinutes,
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// El mismo trabajo que con una persona real: el tiempo de respuesta no dice si el usuario existe.
		if _, err := newHash(ctx, password); err != nil {
			return Attempt{}, err
		}
		return Attempt{}, ErrNoAttempts
	}
	if err != nil {
		return Attempt{}, err
	}
	attempt := Attempt{EmployeeID: row.ID, EmployeePublicID: row.PublicID}
	ok, err := Hash(row.PasswordHash).matches(ctx, password)
	if err != nil {
		return attempt, err
	}
	if !ok || row.HasExpiredPassword {
		return attempt, ErrWrongPassword
	}
	attempt.accepted = Hash(row.PasswordHash)
	return attempt, nil
}

// ChangePassword guarda la clave nueva y cierra las demás sesiones de la persona.
func (s *Service) ChangePassword(ctx context.Context, a Attempt, session Session, password Hash) error {
	if err := accepted(s.queries.ChangePassword(ctx, store.ChangePasswordParams{
		ID: a.EmployeeID, CurrentHash: string(a.accepted), NewHash: string(password),
	})); err != nil {
		return err
	}
	return s.queries.RevokeSessionsExcept(ctx, store.RevokeSessionsExceptParams{EmployeeID: a.EmployeeID, KeptID: session.ID})
}

// ChangePIN guarda el PIN nuevo.
func (s *Service) ChangePIN(ctx context.Context, a Attempt, pin Hash) error {
	return accepted(s.queries.ChangePIN(ctx, store.ChangePINParams{
		ID: a.EmployeeID, CurrentHash: string(a.accepted), PinHash: string(pin),
	}))
}

// accepted convierte «ninguna fila» en clave incorrecta: cambió, o dieron de baja a la persona, tras comprobarla.
func accepted(rows int64, err error) error {
	if err == nil && rows == 0 {
		return ErrWrongPassword
	}
	return err
}

// NewTemporaryPassword genera una clave temporal y su huella.
func NewTemporaryPassword(ctx context.Context) (string, Hash, error) {
	password := rand.Text()[:12]
	hash, err := newHash(ctx, password)
	return password, hash, err
}

// SetTemporaryPassword pone una clave que vence en 24 horas y cierra todas las sesiones. Devuelve de quién es.
func (s *Service) SetTemporaryPassword(ctx context.Context, username string, password Hash) (uuid.UUID, error) {
	row, err := s.queries.SetTemporaryPassword(ctx, store.SetTemporaryPasswordParams{
		Username: normalizeUsername(username), NewHash: string(password), ValidHours: temporaryPasswordHours,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrEmployeeNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return row.PublicID, s.queries.RevokeSessionsExcept(ctx, store.RevokeSessionsExceptParams{EmployeeID: row.ID})
}
