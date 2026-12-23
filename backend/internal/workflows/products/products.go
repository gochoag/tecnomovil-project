// Package products coordina los cambios del catálogo: cada uno comprueba el permiso y va con su auditoría en una sola
// transacción. Ver el catálogo no pide permiso: basta una sesión.
package products

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

// Service reúne los casos de uso del catálogo.
type Service struct {
	access  *access.Service
	catalog *catalog.Service
}

// New construye los casos de uso sobre el pool del proceso.
func New(pool *pgxpool.Pool) *Service {
	return &Service{access: access.New(pool), catalog: catalog.New(pool)}
}

// Bind devuelve los casos de uso dentro de tx: cada uno confirma en un punto de guardado.
func (s *Service) Bind(tx pgx.Tx) *Service {
	return &Service{access: s.access.Bind(tx), catalog: s.catalog.Bind(tx)}
}

// edit ejecuta un cambio del catálogo. fn completa la entrada de auditoría con lo que cambió.
func (s *Service) edit(ctx context.Context, session identity.Session, action, entityType string, id uuid.UUID, fn func(*catalog.Service, *audit.Entry) error) error {
	entry := audit.Entry{Action: entityType + "." + action, EntityType: entityType, EntityID: id}
	return s.access.Change(ctx, session, access.EditCatalog, entry, func(tx pgx.Tx, e *audit.Entry) error { return fn(s.catalog.Bind(tx), e) })
}

// Categories devuelve todas las categorías, también las desactivadas.
func (s *Service) Categories(ctx context.Context) ([]catalog.Group, error) {
	return s.catalog.Categories(ctx)
}

// Brands devuelve todas las marcas, también las desactivadas.
func (s *Service) Brands(ctx context.Context) ([]catalog.Group, error) {
	return s.catalog.Brands(ctx)
}

// TaxClasses devuelve los tipos de impuesto.
func (s *Service) TaxClasses(ctx context.Context) ([]catalog.Group, error) {
	return s.catalog.TaxClasses(ctx)
}

// Products busca productos y dice si hay más después de los que devuelve.
func (s *Service) Products(ctx context.Context, search string, after *uuid.UUID) ([]catalog.Product, bool, error) {
	return s.catalog.Products(ctx, search, after)
}

// Product devuelve un producto con sus presentaciones.
func (s *Service) Product(ctx context.Context, id uuid.UUID) (catalog.Product, error) {
	return s.catalog.Product(ctx, id)
}

// CreateCategory crea una categoría.
func (s *Service) CreateCategory(ctx context.Context, session identity.Session, name string) (catalog.Group, error) {
	return s.createGroup(ctx, session, "category", name, (*catalog.Service).CreateCategory)
}

// UpdateCategory cambia el nombre de una categoría, la desactiva o la reactiva.
func (s *Service) UpdateCategory(ctx context.Context, session identity.Session, id uuid.UUID, c catalog.GroupChange) (catalog.Group, error) {
	return s.updateGroup(ctx, session, "category", id, c, (*catalog.Service).UpdateCategory)
}

// CreateBrand crea una marca.
func (s *Service) CreateBrand(ctx context.Context, session identity.Session, name string) (catalog.Group, error) {
	return s.createGroup(ctx, session, "brand", name, (*catalog.Service).CreateBrand)
}

// UpdateBrand cambia el nombre de una marca, la desactiva o la reactiva.
func (s *Service) UpdateBrand(ctx context.Context, session identity.Session, id uuid.UUID, c catalog.GroupChange) (catalog.Group, error) {
	return s.updateGroup(ctx, session, "brand", id, c, (*catalog.Service).UpdateBrand)
}

func (s *Service) createGroup(ctx context.Context, session identity.Session, entityType, name string,
	create func(*catalog.Service, context.Context, string) (catalog.Group, error)) (created catalog.Group, err error) {
	err = s.edit(ctx, session, "create", entityType, uuid.Nil, func(s *catalog.Service, e *audit.Entry) (err error) {
		created, err = create(s, ctx, name)
		e.EntityID, e.Changes = created.PublicID, catalog.GroupChange{Name: &created.Name}
		return err
	})
	return created, err
}

func (s *Service) updateGroup(ctx context.Context, session identity.Session, entityType string, id uuid.UUID, c catalog.GroupChange,
	update func(*catalog.Service, context.Context, uuid.UUID, catalog.GroupChange) (catalog.Group, error)) (updated catalog.Group, err error) {
	err = s.edit(ctx, session, "update", entityType, id, func(s *catalog.Service, e *audit.Entry) (err error) {
		updated, err = update(s, ctx, id, c)
		e.Changes = c
		return err
	})
	return updated, err
}

// CreateProduct registra un producto con sus presentaciones.
func (s *Service) CreateProduct(ctx context.Context, session identity.Session, p catalog.NewProduct) (created catalog.Product, err error) {
	err = s.edit(ctx, session, "create", "product", uuid.Nil, func(s *catalog.Service, e *audit.Entry) (err error) {
		created, err = s.CreateProduct(ctx, p)
		e.EntityID, e.Changes = created.PublicID, created
		return err
	})
	return created, err
}

// UpdateProduct corrige un producto, lo desactiva o lo reactiva.
func (s *Service) UpdateProduct(ctx context.Context, session identity.Session, id uuid.UUID, c catalog.ProductChange) (updated catalog.Product, err error) {
	err = s.edit(ctx, session, "update", "product", id, func(s *catalog.Service, e *audit.Entry) (err error) {
		updated, err = s.UpdateProduct(ctx, id, c)
		e.Changes = c
		return err
	})
	return updated, err
}

// CreateVariant agrega una presentación a un producto.
func (s *Service) CreateVariant(ctx context.Context, session identity.Session, productID uuid.UUID, v catalog.NewVariant) (created catalog.Variant, err error) {
	err = s.edit(ctx, session, "create", "variant", uuid.Nil, func(s *catalog.Service, e *audit.Entry) (err error) {
		created, err = s.CreateVariant(ctx, productID, v)
		e.EntityID, e.Changes = created.PublicID, created
		return err
	})
	return created, err
}

// UpdateVariant corrige una presentación, la desactiva o la reactiva.
func (s *Service) UpdateVariant(ctx context.Context, session identity.Session, id uuid.UUID, c catalog.VariantChange) (updated catalog.Variant, err error) {
	err = s.edit(ctx, session, "update", "variant", id, func(s *catalog.Service, e *audit.Entry) (err error) {
		updated, err = s.UpdateVariant(ctx, id, c)
		e.Changes = c
		return err
	})
	return updated, err
}
