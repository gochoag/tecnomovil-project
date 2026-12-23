package products

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

// Dos personas a la vez sobre el catálogo: la segunda espera a la primera y ninguna pisa a la otra.
func TestRaces(t *testing.T) {
	pool := dbtest.Pool(t)
	// Lo creado lleva este nombre, para borrarlo al terminar.
	prefix := "Carrera " + uuid.NewString()[:8]
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, prefix+"%"); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	clean := func() {
		exec("DELETE FROM product_variants WHERE product_id IN (SELECT id FROM products WHERE name LIKE $1)")
		exec("DELETE FROM products WHERE name LIKE $1")
		exec("DELETE FROM categories WHERE name LIKE $1")
		exec("DELETE FROM brands WHERE name LIKE $1")
	}
	t.Cleanup(clean)
	owner := identity.Session{Person: identity.Person{IsOwner: true}}
	ctx := t.Context()
	bind := func(db pgx.Tx) *Service { return New(nil).Bind(db) }
	race := func(t *testing.T, first, second func(*Service) error) (error, error) {
		t.Helper()
		return dbtest.Race(t, pool, func(db pgx.Tx) error { return first(bind(db)) }, func(db pgx.Tx) error { return second(bind(db)) })
	}
	var tax uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT public_id FROM tax_classes WHERE code = 'standard'").Scan(&tax); err != nil {
		t.Fatal(err)
	}
	var category catalog.Group
	var a15 catalog.Product
	product := func(name string, variants ...catalog.NewVariant) catalog.NewProduct {
		return catalog.NewProduct{Name: prefix + " " + name, CategoryID: category.PublicID, TaxClassID: tax, Variants: variants}
	}
	variant := func(name, barcode string) catalog.NewVariant {
		return catalog.NewVariant{Name: name, Barcode: barcode, Condition: "new", Tracking: "unit"}
	}
	barcode := uuid.NewString()
	reset := func(t *testing.T) {
		t.Helper()
		clean()
		s := bind(dbtest.Committed(pool, nil))
		var err error
		if category, err = s.CreateCategory(ctx, owner, prefix+" Celulares"); err != nil {
			t.Fatal(err)
		}
		if a15, err = s.CreateProduct(ctx, owner, product("A15", variant("128 GB", ""))); err != nil {
			t.Fatal(err)
		}
	}
	current := func(t *testing.T) catalog.Product {
		t.Helper()
		p, err := bind(dbtest.Committed(pool, nil)).Product(ctx, a15.PublicID)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	for name, tt := range map[string]struct {
		do   func(*Service) error
		want error
	}{
		"la misma categoría": {func(s *Service) error { _, err := s.CreateCategory(ctx, owner, prefix+" Micas"); return err }, catalog.ErrCategoryTaken},
		"la misma marca":     {func(s *Service) error { _, err := s.CreateBrand(ctx, owner, prefix+" Samsung"); return err }, catalog.ErrBrandTaken},
		"el mismo producto": {func(s *Service) error {
			_, err := s.CreateProduct(ctx, owner, product("A16", variant("", "")))
			return err
		}, catalog.ErrProductTaken},
		"la misma presentación": {func(s *Service) error {
			_, err := s.CreateVariant(ctx, owner, a15.PublicID, variant("256 GB", ""))
			return err
		}, catalog.ErrVariantTaken},
	} {
		t.Run(name, func(t *testing.T) {
			reset(t)
			if first, second := race(t, tt.do, tt.do); first != nil || !errors.Is(second, tt.want) {
				t.Errorf("primera: %v, segunda: %v, se esperaba %v", first, second, tt.want)
			}
		})
	}
	t.Run("el mismo código de barras en dos productos", func(t *testing.T) {
		reset(t)
		first, second := race(t,
			func(s *Service) error {
				_, err := s.CreateProduct(ctx, owner, product("A16", variant("", barcode)))
				return err
			},
			func(s *Service) error {
				_, err := s.UpdateVariant(ctx, owner, a15.Variants[0].PublicID, catalog.VariantChange{Barcode: &barcode})
				return err
			})
		if first != nil || !errors.Is(second, catalog.ErrBarcodeTaken) || current(t).Variants[0].Barcode != "" {
			t.Errorf("primera: %v, segunda: %v, quedó %+v", first, second, current(t))
		}
	})
	t.Run("dos altas a la vez reciben SKU distintos", func(t *testing.T) {
		reset(t)
		var one catalog.Product
		var two catalog.Variant
		first, second := race(t,
			func(s *Service) (err error) {
				one, err = s.CreateProduct(ctx, owner, product("A16", variant("128 GB", ""), variant("256 GB", "")))
				return err
			},
			func(s *Service) (err error) {
				two, err = s.CreateVariant(ctx, owner, a15.PublicID, variant("256 GB", ""))
				return err
			})
		if first != nil || second != nil || two.SKU == "" || slices.ContainsFunc(one.Variants, func(v catalog.Variant) bool { return v.SKU == two.SKU }) {
			t.Errorf("primera: %v %+v, segunda: %v %+v", first, one.Variants, second, two)
		}
	})
	// Cada una cambia un dato distinto y los dos quedan: la segunda parte de lo que guardó la primera.
	t.Run("dos correcciones del mismo producto", func(t *testing.T) {
		reset(t)
		first, second := race(t,
			func(s *Service) error {
				_, err := s.UpdateProduct(ctx, owner, a15.PublicID, catalog.ProductChange{Name: ptr(prefix + " A15 5G")})
				return err
			},
			func(s *Service) error {
				_, err := s.UpdateProduct(ctx, owner, a15.PublicID, catalog.ProductChange{RequiresCustomer: ptr(true)})
				return err
			})
		if p := current(t); first != nil || second != nil || p.Name != prefix+" A15 5G" || !p.RequiresCustomer {
			t.Errorf("primera: %v, segunda: %v, quedó %+v", first, second, p)
		}
	})
	t.Run("dos correcciones de la misma presentación", func(t *testing.T) {
		reset(t)
		id := a15.Variants[0].PublicID
		first, second := race(t,
			func(s *Service) error {
				_, err := s.UpdateVariant(ctx, owner, id, catalog.VariantChange{Name: ptr("256 GB")})
				return err
			},
			func(s *Service) error {
				_, err := s.UpdateVariant(ctx, owner, id, catalog.VariantChange{WarrantyDays: ptr(int32(90))})
				return err
			})
		if v := current(t).Variants[0]; first != nil || second != nil || v.Name != "256 GB" || v.WarrantyDays != 90 {
			t.Errorf("primera: %v, segunda: %v, quedó %+v", first, second, v)
		}
	})
	// Una pone open box y la otra garantía: juntas romperían la regla, así que la segunda se rechaza.
	t.Run("open box y garantía a la vez", func(t *testing.T) {
		reset(t)
		id := a15.Variants[0].PublicID
		first, second := race(t,
			func(s *Service) error {
				_, err := s.UpdateVariant(ctx, owner, id, catalog.VariantChange{Condition: ptr("open_box")})
				return err
			},
			func(s *Service) error {
				_, err := s.UpdateVariant(ctx, owner, id, catalog.VariantChange{WarrantyDays: ptr(int32(90))})
				return err
			})
		if v := current(t).Variants[0]; first != nil || !errors.Is(second, catalog.ErrOpenBox) || v.Condition != "open_box" || v.WarrantyDays != 0 {
			t.Errorf("primera: %v, segunda: %v, quedó %+v", first, second, v)
		}
	})
}
