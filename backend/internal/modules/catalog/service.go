// Package catalog es el propietario de las categorías, las marcas, los productos y sus presentaciones.
package catalog

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/shared/text"
)

var (
	ErrNotFound         = errors.New("no hay nada en el catálogo con ese identificador")
	ErrInvalidName      = errors.New("el nombre está vacío, es muy largo o tiene caracteres que no se ven")
	ErrInvalidBarcode   = errors.New("el código de barras debe tener entre 4 y 64 caracteres, sin espacios ni tildes")
	ErrOpenBox          = errors.New("un open box se cuenta por IMEI y no tiene garantía")
	ErrCategoryTaken    = errors.New("otra categoría ya tiene ese nombre")
	ErrBrandTaken       = errors.New("otra marca ya tiene ese nombre")
	ErrProductTaken     = errors.New("otro producto de esa marca ya tiene ese nombre")
	ErrVariantTaken     = errors.New("el producto ya tiene esa presentación")
	ErrBarcodeTaken     = errors.New("otra presentación ya tiene ese código de barras")
	ErrCategoryInactive = errors.New("la categoría está desactivada")
	ErrBrandInactive    = errors.New("la marca está desactivada")
	ErrTaxClassInactive = errors.New("el impuesto está desactivado")
	ErrVariantInUse     = errors.New("la presentación ya tiene existencias o ventas: no cambia cómo se cuenta")
)

// Las reglas que comprueba la base, con el error de cada una.
var violations = map[string]error{
	"categories_name_uidx":            ErrCategoryTaken,
	"brands_name_uidx":                ErrBrandTaken,
	"products_name_uidx":              ErrProductTaken,
	"product_variants_name_uidx":      ErrVariantTaken,
	"product_variants_barcode_key":    ErrBarcodeTaken,
	"product_variants_barcode_check":  ErrInvalidBarcode,
	"product_variants_open_box_check": ErrOpenBox,
}

// Service reúne las operaciones sobre el catálogo.
type Service struct {
	queries *store.Queries
}

// New construye el servicio sobre el pool del proceso.
func New(pool *pgxpool.Pool) *Service {
	return &Service{queries: store.New(pool)}
}

// Bind devuelve el servicio dentro de la transacción del caso de uso.
func (s *Service) Bind(tx pgx.Tx) *Service {
	return &Service{queries: s.queries.WithTx(tx)}
}

// Group es una categoría, una marca o un tipo de impuesto: lo que se elige para un producto. Desactivado ya no se puede
// elegir, y los productos que lo tenían siguen igual.
type Group struct {
	PublicID uuid.UUID
	Name     string
	IsActive bool
}

// GroupChange son los datos que cambian de una categoría o una marca. Lo nulo queda igual.
type GroupChange struct {
	Name     *string `json:"name,omitempty"`
	IsActive *bool   `json:"is_active,omitempty"`
}

// Categories devuelve todas las categorías por nombre, también las desactivadas.
func (s *Service) Categories(ctx context.Context) ([]Group, error) {
	return newGroups(s.queries.ListCategories(ctx))
}

// CreateCategory crea una categoría.
func (s *Service) CreateCategory(ctx context.Context, name string) (Group, error) {
	name, err := normalizeName(name, groupNameLimit)
	if err != nil {
		return Group{}, err
	}
	row, err := s.queries.InsertCategory(ctx, name)
	return Group(row), translate(err)
}

// UpdateCategory cambia una categoría.
func (s *Service) UpdateCategory(ctx context.Context, id uuid.UUID, c GroupChange) (Group, error) {
	if err := normalize(c.Name, groupNameLimit); err != nil {
		return Group{}, err
	}
	row, err := s.queries.UpdateCategory(ctx, store.UpdateCategoryParams{PublicID: id, Name: c.Name, IsActive: c.IsActive})
	return Group(row), translate(err)
}

// Brands devuelve todas las marcas por nombre, también las desactivadas.
func (s *Service) Brands(ctx context.Context) ([]Group, error) {
	return newGroups(s.queries.ListBrands(ctx))
}

// CreateBrand crea una marca.
func (s *Service) CreateBrand(ctx context.Context, name string) (Group, error) {
	name, err := normalizeName(name, groupNameLimit)
	if err != nil {
		return Group{}, err
	}
	row, err := s.queries.InsertBrand(ctx, name)
	return Group(row), translate(err)
}

// UpdateBrand cambia una marca.
func (s *Service) UpdateBrand(ctx context.Context, id uuid.UUID, c GroupChange) (Group, error) {
	if err := normalize(c.Name, groupNameLimit); err != nil {
		return Group{}, err
	}
	row, err := s.queries.UpdateBrand(ctx, store.UpdateBrandParams{PublicID: id, Name: c.Name, IsActive: c.IsActive})
	return Group(row), translate(err)
}

// TaxClasses devuelve los tipos de impuesto, primero el general.
func (s *Service) TaxClasses(ctx context.Context) ([]Group, error) {
	return newGroups(s.queries.ListTaxClasses(ctx))
}

func newGroups[R store.ListCategoriesRow | store.ListBrandsRow | store.ListTaxClassesRow](rows []R, err error) ([]Group, error) {
	groups := make([]Group, len(rows))
	for i, row := range rows {
		groups[i] = Group(row)
	}
	return groups, err
}

const (
	groupNameLimit   = 60
	productNameLimit = 120
	variantNameLimit = 60
	barcodeLimit     = 64
)

func normalizeName(name string, limit int) (string, error) {
	name, ok := text.Line(name, limit)
	if !ok {
		return "", ErrInvalidName
	}
	return name, nil
}

// normalize limpia en su lugar el nombre nuevo, si lo hay: la auditoría anota lo que se guardó.
func normalize(name *string, limit int) (err error) {
	if name != nil {
		*name, err = normalizeName(*name, limit)
	}
	return err
}

// translate convierte lo que rechaza la base en un error del catálogo.
func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && violations[pgErr.ConstraintName] != nil {
		return violations[pgErr.ConstraintName]
	}
	return err
}
