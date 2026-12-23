package catalog

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/shared/text"
)

// Variant es una presentación de un producto: «128 GB azul». Name está vacío si no hace falta distinguirla, y Barcode, si
// no tiene. Sus etiquetas JSON son las de la auditoría.
type Variant struct {
	PublicID     uuid.UUID `json:"id"`
	SKU          string    `json:"sku"`
	Name         string    `json:"name"`
	Barcode      string    `json:"barcode,omitempty"`
	Condition    string    `json:"condition"`
	Tracking     string    `json:"tracking"`
	WarrantyDays int32     `json:"warranty_days"`
	IsActive     bool      `json:"is_active"`
}

// NewVariant son los datos para registrar una presentación. El SKU lo pone el sistema.
type NewVariant struct {
	Name, Barcode       string
	Condition, Tracking string
	WarrantyDays        int32
}

// VariantChange son los datos que cambian de una presentación. Lo nulo queda igual; un Barcode vacío lo quita.
type VariantChange struct {
	Name         *string `json:"name,omitempty"`
	Barcode      *string `json:"barcode,omitempty"`
	Condition    *string `json:"condition,omitempty"`
	Tracking     *string `json:"tracking,omitempty"`
	WarrantyDays *int32  `json:"warranty_days,omitempty"`
	IsActive     *bool   `json:"is_active,omitempty"`
}

func newVariant(row store.ProductVariant) Variant {
	v := Variant{
		PublicID: row.PublicID, SKU: row.Sku, Name: row.Name, Condition: row.Condition, Tracking: row.Tracking,
		WarrantyDays: row.WarrantyDays, IsActive: row.IsActive,
	}
	if row.Barcode != nil {
		v.Barcode = *row.Barcode
	}
	return v
}

// CreateVariant agrega una presentación a un producto.
func (s *Service) CreateVariant(ctx context.Context, productID uuid.UUID, v NewVariant) (Variant, error) {
	id, err := s.queries.FindProduct(ctx, productID)
	if err != nil {
		return Variant{}, translate(err)
	}
	return s.insertVariant(ctx, id, v)
}

func (s *Service) insertVariant(ctx context.Context, productID int64, v NewVariant) (Variant, error) {
	name, err := optionalLine(v.Name, variantNameLimit, ErrInvalidName)
	if err != nil {
		return Variant{}, err
	}
	barcode, err := optionalLine(v.Barcode, barcodeLimit, ErrInvalidBarcode)
	if err != nil {
		return Variant{}, err
	}
	if err := s.queries.LockSKUs(ctx); err != nil {
		return Variant{}, err
	}
	row, err := s.queries.InsertVariant(ctx, store.InsertVariantParams{
		ProductID: productID, Barcode: optional(barcode), Name: name, Condition: v.Condition, Tracking: v.Tracking, WarrantyDays: v.WarrantyDays,
	})
	return newVariant(row), translate(err)
}

// UpdateVariant cambia una presentación. Cómo se cuenta solo cambia mientras no tenga existencias ni ventas.
func (s *Service) UpdateVariant(ctx context.Context, id uuid.UUID, c VariantChange) (Variant, error) {
	var err error
	if c.Name != nil {
		if *c.Name, err = optionalLine(*c.Name, variantNameLimit, ErrInvalidName); err != nil {
			return Variant{}, err
		}
	}
	if c.Barcode != nil {
		if *c.Barcode, err = optionalLine(*c.Barcode, barcodeLimit, ErrInvalidBarcode); err != nil {
			return Variant{}, err
		}
	}
	row, err := s.queries.LockVariant(ctx, id)
	if err != nil {
		return Variant{}, translate(err)
	}
	if c.Barcode != nil {
		row.Barcode = optional(*c.Barcode)
	}
	set(&row.Name, c.Name)
	set(&row.Condition, c.Condition)
	set(&row.Tracking, c.Tracking)
	set(&row.WarrantyDays, c.WarrantyDays)
	set(&row.IsActive, c.IsActive)
	row, err = s.queries.UpdateVariant(ctx, store.UpdateVariantParams{
		ID: row.ID, Barcode: row.Barcode, Name: row.Name, Condition: row.Condition, Tracking: row.Tracking,
		WarrantyDays: row.WarrantyDays, IsActive: row.IsActive,
	})
	// Las existencias y las ventas apuntan a la presentación junto con cómo se cuenta.
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23503" {
		return Variant{}, ErrVariantInUse
	}
	return newVariant(row), translate(err)
}

// optionalLine limpia un texto que puede quedar vacío.
func optionalLine(s string, limit int, invalid error) (string, error) {
	s, ok := text.Line(s, limit)
	if !ok && s != "" {
		return "", invalid
	}
	return s, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
