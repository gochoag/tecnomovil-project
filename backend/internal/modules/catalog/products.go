package catalog

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog/internal/store"
)

// Product es un producto con sus presentaciones. Sus etiquetas JSON son las de la auditoría.
type Product struct {
	PublicID         uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	CategoryID       uuid.UUID  `json:"category_id"`
	BrandID          *uuid.UUID `json:"brand_id,omitempty"`
	TaxClassID       uuid.UUID  `json:"tax_class_id"`
	RequiresCustomer bool       `json:"requires_customer"`
	IsActive         bool       `json:"is_active"`
	Variants         []Variant  `json:"variants"`
}

// NewProduct son los datos para registrar un producto. BrandID nulo es un producto sin marca.
type NewProduct struct {
	Name             string
	CategoryID       uuid.UUID
	BrandID          *uuid.UUID
	TaxClassID       uuid.UUID
	RequiresCustomer bool
	Variants         []NewVariant
}

// ProductChange son los datos que cambian de un producto. Lo nulo queda igual; un BrandID sin valor le quita la marca, y
// así lo anota la auditoría.
type ProductChange struct {
	Name             *string        `json:"name,omitempty"`
	CategoryID       *uuid.UUID     `json:"category_id,omitempty"`
	BrandID          *uuid.NullUUID `json:"brand_id,omitempty"`
	TaxClassID       *uuid.UUID     `json:"tax_class_id,omitempty"`
	RequiresCustomer *bool          `json:"requires_customer,omitempty"`
	IsActive         *bool          `json:"is_active,omitempty"`
}

const pageSize = 50

// Products devuelve los productos por nombre, de 50 en 50 y también los desactivados. Cada palabra de search debe estar
// en el nombre, la marca, la categoría o una presentación. after es el último que ya se vio; more dice si hay más.
func (s *Service) Products(ctx context.Context, search string, after *uuid.UUID) (products []Product, more bool, err error) {
	// PostgreSQL rechaza el texto con caracteres nulos o que no es UTF-8.
	words := strings.FieldsFunc(search, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == utf8.RuneError
	})
	products, err = s.listProducts(ctx, store.ListProductsParams{Words: words, After: after, RowLimit: pageSize + 1})
	if len(products) > pageSize {
		return products[:pageSize], true, err
	}
	return products, false, err
}

// Product devuelve un producto.
func (s *Service) Product(ctx context.Context, id uuid.UUID) (Product, error) {
	products, err := s.listProducts(ctx, store.ListProductsParams{PublicID: &id, RowLimit: 1})
	if err != nil {
		return Product{}, err
	}
	if len(products) == 0 {
		return Product{}, ErrNotFound
	}
	return products[0], nil
}

func (s *Service) listProducts(ctx context.Context, params store.ListProductsParams) ([]Product, error) {
	rows, err := s.queries.ListProducts(ctx, params)
	if err != nil {
		return nil, err
	}
	products, ids, position := make([]Product, len(rows)), make([]int64, len(rows)), map[int64]int{}
	for i, row := range rows {
		products[i] = Product{
			PublicID: row.PublicID, Name: row.Name, CategoryID: row.CategoryID, BrandID: row.BrandID, TaxClassID: row.TaxClassID,
			RequiresCustomer: row.RequiresCustomer, IsActive: row.IsActive, Variants: []Variant{},
		}
		ids[i], position[row.ID] = row.ID, i
	}
	variants, err := s.queries.ListVariants(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, v := range variants {
		p := &products[position[v.ProductID]]
		p.Variants = append(p.Variants, newVariant(v))
	}
	return products, nil
}

// CreateProduct registra un producto con sus presentaciones.
func (s *Service) CreateProduct(ctx context.Context, p NewProduct) (Product, error) {
	var params store.UpdateProductParams
	change := ProductChange{Name: &p.Name, CategoryID: &p.CategoryID, TaxClassID: &p.TaxClassID, RequiresCustomer: &p.RequiresCustomer}
	if p.BrandID != nil {
		change.BrandID = &uuid.NullUUID{UUID: *p.BrandID, Valid: true}
	}
	if err := s.apply(ctx, &params, change); err != nil {
		return Product{}, err
	}
	row, err := s.queries.InsertProduct(ctx, store.InsertProductParams{
		CategoryID: params.CategoryID, BrandID: params.BrandID, TaxClassID: params.TaxClassID, Name: params.Name, RequiresCustomer: params.RequiresCustomer,
	})
	if err != nil {
		return Product{}, translate(err)
	}
	for _, v := range p.Variants {
		if _, err := s.insertVariant(ctx, row.ID, v); err != nil {
			return Product{}, err
		}
	}
	return s.Product(ctx, row.PublicID)
}

// UpdateProduct cambia un producto.
// shortcut: lo desactiva sin mirar si tiene existencias; agregarlo con el módulo de inventario.
func (s *Service) UpdateProduct(ctx context.Context, id uuid.UUID, c ProductChange) (Product, error) {
	row, err := s.queries.LockProduct(ctx, id)
	if err != nil {
		return Product{}, translate(err)
	}
	params := store.UpdateProductParams(row)
	if err := s.apply(ctx, &params, c); err != nil {
		return Product{}, err
	}
	if err := s.queries.UpdateProduct(ctx, params); err != nil {
		return Product{}, translate(err)
	}
	return s.Product(ctx, id)
}

// apply pone en p los datos nuevos, ya comprobados.
func (s *Service) apply(ctx context.Context, p *store.UpdateProductParams, c ProductChange) error {
	if err := normalize(c.Name, productNameLimit); err != nil {
		return err
	}
	if c.CategoryID != nil {
		row, err := s.queries.FindCategory(ctx, *c.CategoryID)
		if err := choose(&p.CategoryID, row.ID, row.IsActive, err, ErrCategoryInactive); err != nil {
			return err
		}
	}
	if c.TaxClassID != nil {
		row, err := s.queries.FindTaxClass(ctx, *c.TaxClassID)
		if err := choose(&p.TaxClassID, row.ID, row.IsActive, err, ErrTaxClassInactive); err != nil {
			return err
		}
	}
	if c.BrandID != nil && !c.BrandID.Valid {
		p.BrandID = nil
	} else if c.BrandID != nil {
		var brand int64
		set(&brand, p.BrandID)
		row, err := s.queries.FindBrand(ctx, c.BrandID.UUID)
		if err := choose(&brand, row.ID, row.IsActive, err, ErrBrandInactive); err != nil {
			return err
		}
		p.BrandID = &brand
	}
	set(&p.Name, c.Name)
	set(&p.RequiresCustomer, c.RequiresCustomer)
	set(&p.IsActive, c.IsActive)
	return nil
}

// choose pone en field lo elegido si existe y está activo. Lo desactivado solo lo conserva el producto que ya lo tenía.
func choose(field *int64, id int64, isActive bool, err, inactive error) error {
	if err != nil {
		return translate(err)
	}
	if !isActive && id != *field {
		return inactive
	}
	*field = id
	return nil
}

// set cambia un dato si hay uno nuevo.
func set[T any](field *T, change *T) {
	if change != nil {
		*field = *change
	}
}
