package catalog

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

type fixture struct {
	*Service
	t                  *testing.T
	tx                 pgx.Tx
	phones, micas      Group
	samsung            Group
	standard, zeroRate Group
}

func setup(t *testing.T) fixture {
	t.Helper()
	tx := dbtest.Begin(t)
	f := fixture{Service: New(nil).Bind(tx), t: t, tx: tx}
	f.phones = must(f.CreateCategory(t.Context(), "Catálogo Celulares"))(t)
	f.micas = must(f.CreateCategory(t.Context(), "Catálogo Micas"))(t)
	f.samsung = must(f.CreateBrand(t.Context(), "Catálogo Samsung"))(t)
	for code, class := range map[string]*Group{"standard": &f.standard, "zero": &f.zeroRate} {
		if err := tx.QueryRow(t.Context(), "SELECT public_id, name, is_active FROM tax_classes WHERE code = $1", code).Scan(&class.PublicID, &class.Name, &class.IsActive); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// must da el resultado de una llamada que no puede fallar.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ptr[T any](v T) *T { return &v }

func brand(id uuid.UUID) *uuid.NullUUID { return &uuid.NullUUID{UUID: id, Valid: true} }

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	tag, err := f.tx.Exec(f.t.Context(), sql, args...)
	if err != nil || tag.RowsAffected() == 0 {
		f.t.Fatalf("%d filas: %s: %v", tag.RowsAffected(), sql, err)
	}
}

// attempt ejecuta fn y deshace sus cambios: un error de la base deja la transacción sin servir.
func (f fixture) attempt(fn func() error) error {
	f.t.Helper()
	if _, err := f.tx.Exec(f.t.Context(), "SAVEPOINT attempt"); err != nil {
		f.t.Fatal(err)
	}
	err := fn()
	if _, err := f.tx.Exec(f.t.Context(), "ROLLBACK TO SAVEPOINT attempt"); err != nil {
		f.t.Fatal(err)
	}
	return err
}

// phone son los datos de un celular con una presentación.
func (f fixture) phone(name string) NewProduct {
	return NewProduct{
		Name: name, CategoryID: f.phones.PublicID, BrandID: &f.samsung.PublicID, TaxClassID: f.standard.PublicID, RequiresCustomer: true,
		Variants: []NewVariant{{Name: "128 GB azul", Condition: "new", Tracking: "unit", WarrantyDays: 365}},
	}
}

func (f fixture) create(p NewProduct) Product {
	f.t.Helper()
	return must(f.CreateProduct(f.t.Context(), p))(f.t)
}

func (f fixture) want(got, want any) {
	f.t.Helper()
	if !reflect.DeepEqual(got, want) {
		f.t.Errorf("%+v\nse esperaba\n%+v", got, want)
	}
}

func TestGroups(t *testing.T) {
	for name, kind := range map[string]struct {
		create func(*Service, string) (Group, error)
		update func(*Service, uuid.UUID, GroupChange) (Group, error)
		list   func(*Service) ([]Group, error)
		taken  error
	}{
		"categoría": {
			func(s *Service, name string) (Group, error) { return s.CreateCategory(t.Context(), name) },
			func(s *Service, id uuid.UUID, c GroupChange) (Group, error) {
				return s.UpdateCategory(t.Context(), id, c)
			},
			func(s *Service) ([]Group, error) { return s.Categories(t.Context()) }, ErrCategoryTaken,
		},
		"marca": {
			func(s *Service, name string) (Group, error) { return s.CreateBrand(t.Context(), name) },
			func(s *Service, id uuid.UUID, c GroupChange) (Group, error) { return s.UpdateBrand(t.Context(), id, c) },
			func(s *Service) ([]Group, error) { return s.Brands(t.Context()) }, ErrBrandTaken,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			// zeta se crea antes: el orden de la lista no es el de creación.
			zeta := must(kind.create(f.Service, " Zqgrupo \t Zeta "))(t)
			alfa := must(kind.create(f.Service, "zqgrupo alfa"))(t)
			f.want(zeta, Group{zeta.PublicID, "Zqgrupo Zeta", true})

			for _, tt := range []struct {
				name string
				want error
			}{
				{"ZQGRUPO zeta", kind.taken}, {" ", ErrInvalidName}, {"Zq\x00grupo", ErrInvalidName}, {"Zq\xffgrupo", ErrInvalidName},
				{strings.Repeat("ñ", 61), ErrInvalidName}, {strings.Repeat("ñ", 60), nil},
			} {
				if err := f.attempt(func() error { _, err := kind.create(f.Service, tt.name); return err }); !errors.Is(err, tt.want) {
					t.Errorf("crear %q: %v, se esperaba %v", tt.name, err, tt.want)
				}
				if err := f.attempt(func() error { _, err := kind.update(f.Service, alfa.PublicID, GroupChange{Name: &tt.name}); return err }); !errors.Is(err, tt.want) {
					t.Errorf("renombrar a %q: %v, se esperaba %v", tt.name, err, tt.want)
				}
			}
			if _, err := kind.update(f.Service, uuid.New(), GroupChange{}); !errors.Is(err, ErrNotFound) {
				t.Errorf("cambiar una que no existe: %v", err)
			}

			// Cada cambio toca solo lo suyo. La desactivada conserva su nombre y sigue en la lista.
			f.want(must(kind.update(f.Service, zeta.PublicID, GroupChange{IsActive: ptr(false)}))(t), Group{zeta.PublicID, "Zqgrupo Zeta", false})
			if err := f.attempt(func() error { _, err := kind.create(f.Service, "Zqgrupo Zeta"); return err }); !errors.Is(err, kind.taken) {
				t.Errorf("repetir el nombre de una desactivada: %v", err)
			}
			renamed := " Zqgrupo  Yuca "
			f.want(must(kind.update(f.Service, zeta.PublicID, GroupChange{Name: &renamed}))(t), Group{zeta.PublicID, "Zqgrupo Yuca", false})
			f.want(renamed, "Zqgrupo Yuca") // lo que anota la auditoría
			list := slices.DeleteFunc(must(kind.list(f.Service))(t), func(g Group) bool { return !strings.HasPrefix(strings.ToLower(g.Name), "zqgrupo ") })
			f.want(list, []Group{alfa, {zeta.PublicID, "Zqgrupo Yuca", false}})
			f.want(must(kind.update(f.Service, zeta.PublicID, GroupChange{IsActive: ptr(true)}))(t), Group{zeta.PublicID, "Zqgrupo Yuca", true})
		})
	}
}

func TestTaxClasses(t *testing.T) {
	f := setup(t)
	f.exec("UPDATE tax_classes SET is_active = false WHERE public_id = $1", f.zeroRate.PublicID)
	f.zeroRate.IsActive = false
	list := must(f.TaxClasses(t.Context()))(t)
	if i, j := slices.Index(list, f.standard), slices.Index(list, f.zeroRate); i != 0 || j < 0 {
		t.Errorf("impuestos = %+v", list)
	}
}

// skus devuelve los n SKU que siguen al mayor de la base: la de desarrollo puede tener los suyos.
func (f fixture) skus(n int) []string {
	f.t.Helper()
	var last int
	if err := f.tx.QueryRow(f.t.Context(), "SELECT coalesce(max(substr(sku, 2)::bigint), 0) FROM product_variants WHERE sku ~ '^T[0-9]{1,9}$'").Scan(&last); err != nil {
		f.t.Fatal(err)
	}
	skus := make([]string, n)
	for i := range skus {
		skus[i] = fmt.Sprintf("T%d", last+1+i)
	}
	return skus
}

func TestCreateProduct(t *testing.T) {
	f := setup(t)
	f.create(f.phone("Galaxy S26"))
	skus := f.skus(3)
	created := f.create(NewProduct{
		Name: "  Galaxy \t A15 ", CategoryID: f.phones.PublicID, BrandID: &f.samsung.PublicID, TaxClassID: f.standard.PublicID, RequiresCustomer: true,
		Variants: []NewVariant{
			// El lector puede agregar espacios o un salto de línea.
			{Name: " 128 GB  azul ", Barcode: " CATALOGO-0015\n", Condition: "new", Tracking: "unit", WarrantyDays: 365},
			{Name: "128 GB azul", Condition: "open_box", Tracking: "unit"},
			{Name: "Funda", Condition: "new", Tracking: "quantity", WarrantyDays: 30},
		},
	})
	want := Product{
		PublicID: created.PublicID, Name: "Galaxy A15", CategoryID: f.phones.PublicID, BrandID: &f.samsung.PublicID, TaxClassID: f.standard.PublicID,
		RequiresCustomer: true, IsActive: true, Variants: []Variant{
			{SKU: skus[0], Name: "128 GB azul", Barcode: "CATALOGO-0015", Condition: "new", Tracking: "unit", WarrantyDays: 365, IsActive: true},
			{SKU: skus[1], Name: "128 GB azul", Condition: "open_box", Tracking: "unit", IsActive: true},
			{SKU: skus[2], Name: "Funda", Condition: "new", Tracking: "quantity", WarrantyDays: 30, IsActive: true},
		},
	}
	seen := map[uuid.UUID]bool{uuid.Nil: true, created.PublicID: true}
	for i, v := range created.Variants {
		if seen[v.PublicID] {
			t.Errorf("identificador repetido o vacío: %+v", v)
		}
		seen[v.PublicID] = true
		if i < len(want.Variants) {
			want.Variants[i].PublicID = v.PublicID
		}
	}
	f.want(created, want)
	f.want(must(f.Product(t.Context(), created.PublicID))(t), want)

	// Una recarga: sin marca, sin existencias y con una sola presentación, que no hace falta distinguir.
	skus = f.skus(1)
	topUp := f.create(NewProduct{
		Name: "Catálogo Recarga", CategoryID: f.micas.PublicID, TaxClassID: f.zeroRate.PublicID, Variants: []NewVariant{{Condition: "new", Tracking: "none"}},
	})
	f.want(topUp, Product{
		PublicID: topUp.PublicID, Name: "Catálogo Recarga", CategoryID: f.micas.PublicID, TaxClassID: f.zeroRate.PublicID, IsActive: true,
		Variants: []Variant{{PublicID: topUp.Variants[0].PublicID, SKU: skus[0], Condition: "new", Tracking: "none", IsActive: true}},
	})
}

// El SKU sigue al mayor como número, y los que no puso el sistema no cuentan. Las presentaciones salen en el orden en que
// se registraron, no en el del SKU: T10 iría antes que T9.
func TestSKUFollowsTheHighestNumber(t *testing.T) {
	f := setup(t)
	product := f.create(f.phone("Galaxy A15"))
	id, skus := product.PublicID, []string{"T99999999", "T100000000", "T1234567890", "TX-200000000", "T200000000A", "200000000"}
	for _, sku := range skus {
		f.exec("INSERT INTO product_variants (product_id, sku, name, tracking) SELECT id, $2, $2, 'none' FROM products WHERE public_id = $1", id, sku)
	}
	for _, want := range []string{"T100000001", "T100000002"} {
		if v := must(f.CreateVariant(t.Context(), id, NewVariant{Name: want, Condition: "new", Tracking: "none"}))(t); v.SKU != want {
			t.Errorf("SKU = %s, se esperaba %s", v.SKU, want)
		}
		skus = append(skus, want)
	}
	for i, v := range must(f.Product(t.Context(), id))(t).Variants[1:] {
		if v.SKU != skus[i] {
			t.Errorf("presentación %d = %s, se esperaba %s", i+1, v.SKU, skus[i])
		}
	}
}

// Lo que se rechaza y lo que se acepta al registrar un producto.
func TestCreateProductRules(t *testing.T) {
	f := setup(t)
	f.create(f.phone("Galaxy A15"))
	f.create(f.phone("Catálogo A15"))
	noBrand := f.phone("Catálogo Cable")
	noBrand.BrandID = nil
	noBrand.Variants[0].Barcode = "CATALOGO-0001"
	f.create(noBrand)
	xiaomi := must(f.CreateBrand(t.Context(), "Catálogo Xiaomi"))(t)
	for _, tt := range []struct {
		name   string
		change func(*NewProduct)
		want   error
	}{
		{"otro nombre", func(*NewProduct) {}, nil},
		{"sin nombre", func(p *NewProduct) { p.Name = " " }, ErrInvalidName},
		{"nombre de 121", func(p *NewProduct) { p.Name = strings.Repeat("ñ", 121) }, ErrInvalidName},
		{"nombre de 120", func(p *NewProduct) { p.Name = strings.Repeat("ñ", 120) }, nil},
		{"repetido en la marca", func(p *NewProduct) { p.Name = "GALAXY  a15" }, ErrProductTaken},
		{"repetido sin marca", func(p *NewProduct) { p.Name, p.BrandID = "CATÁLOGO cable", nil }, ErrProductTaken},
		{"el mismo nombre en otra marca", func(p *NewProduct) { p.Name, p.BrandID = "Galaxy A15", &xiaomi.PublicID }, nil},
		{"el mismo nombre sin marca", func(p *NewProduct) { p.Name, p.BrandID = "Catálogo A15", nil }, nil},
		{"categoría que no existe", func(p *NewProduct) { p.CategoryID = uuid.New() }, ErrNotFound},
		{"categoría vacía", func(p *NewProduct) { p.CategoryID = uuid.Nil }, ErrNotFound},
		{"marca vacía", func(p *NewProduct) { p.BrandID = &uuid.Nil }, ErrNotFound},
		{"marca que no existe", func(p *NewProduct) { p.BrandID = ptr(uuid.New()) }, ErrNotFound},
		{"impuesto que no existe", func(p *NewProduct) { p.TaxClassID = uuid.New() }, ErrNotFound},
		{"una marca como categoría", func(p *NewProduct) { p.CategoryID = f.samsung.PublicID }, ErrNotFound},
		{"categoría desactivada", func(*NewProduct) {
			f.exec("UPDATE categories SET is_active = false WHERE public_id = $1", f.phones.PublicID)
		}, ErrCategoryInactive},
		{"marca desactivada", func(*NewProduct) {
			f.exec("UPDATE brands SET is_active = false WHERE public_id = $1", f.samsung.PublicID)
		}, ErrBrandInactive},
		{"impuesto desactivado", func(*NewProduct) {
			f.exec("UPDATE tax_classes SET is_active = false WHERE public_id = $1", f.standard.PublicID)
		}, ErrTaxClassInactive},

		{"presentación de 61", func(p *NewProduct) { p.Variants[0].Name = strings.Repeat("ñ", 61) }, ErrInvalidName},
		{"presentación de 60", func(p *NewProduct) { p.Variants[0].Name = strings.Repeat("ñ", 60) }, nil},
		{"presentación con un carácter que no se ve", func(p *NewProduct) { p.Variants[0].Name = "128\x00GB" }, ErrInvalidName},
		{"dos presentaciones iguales", func(p *NewProduct) {
			p.Variants = append(p.Variants, NewVariant{Name: "128 gb AZUL", Condition: "new", Tracking: "quantity"})
		}, ErrVariantTaken},
		{"dos sin nombre", func(p *NewProduct) {
			p.Variants = []NewVariant{{Condition: "new", Tracking: "none"}, {Condition: "new", Tracking: "none"}}
		}, ErrVariantTaken},
		{"open box con garantía", func(p *NewProduct) { p.Variants[0].Condition = "open_box" }, ErrOpenBox},
		{"open box por cantidad", func(p *NewProduct) {
			p.Variants[0] = NewVariant{Name: "128 GB", Condition: "open_box", Tracking: "quantity"}
		}, ErrOpenBox},
		{"open box sin existencias", func(p *NewProduct) {
			p.Variants[0] = NewVariant{Name: "128 GB", Condition: "open_box", Tracking: "none"}
		}, ErrOpenBox},
		{"presentación que no es UTF-8", func(p *NewProduct) { p.Variants[0].Name = "128\xffGB" }, ErrInvalidName},
		{"código que no es UTF-8", func(p *NewProduct) { p.Variants[0].Barcode = "786\xff0001" }, ErrInvalidBarcode},
		{"código de 3", func(p *NewProduct) { p.Variants[0].Barcode = "123" }, ErrInvalidBarcode},
		{"código de 4", func(p *NewProduct) { p.Variants[0].Barcode = "0123" }, nil},
		{"código de 64", func(p *NewProduct) { p.Variants[0].Barcode = strings.Repeat("9", 64) }, nil},
		{"código de 65", func(p *NewProduct) { p.Variants[0].Barcode = strings.Repeat("9", 65) }, ErrInvalidBarcode},
		{"código con un espacio", func(p *NewProduct) { p.Variants[0].Barcode = "7860 0001" }, ErrInvalidBarcode},
		{"código con tilde", func(p *NewProduct) { p.Variants[0].Barcode = "786ñ001" }, ErrInvalidBarcode},
		{"código con un carácter que no se ve", func(p *NewProduct) { p.Variants[0].Barcode = "786\x000001" }, ErrInvalidBarcode},
		{"código de otro producto", func(p *NewProduct) { p.Variants[0].Barcode = "CATALOGO-0001" }, ErrBarcodeTaken},
		{"dos con el mismo código", func(p *NewProduct) {
			p.Variants[0].Barcode = "CATALOGO-0002"
			p.Variants = append(p.Variants, NewVariant{Name: "Otra", Barcode: "CATALOGO-0002", Condition: "new", Tracking: "unit"})
		}, ErrBarcodeTaken},
	} {
		if err := f.attempt(func() error {
			p := f.phone("Galaxy A16")
			tt.change(&p)
			_, err := f.CreateProduct(t.Context(), p)
			return err
		}); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
	}
}

func TestUpdateProduct(t *testing.T) {
	f := setup(t)
	xiaomi := must(f.CreateBrand(t.Context(), "Catálogo Xiaomi"))(t)
	other := f.create(f.phone("Galaxy A16"))
	want := f.create(f.phone("Galaxy A15"))
	update := func(c ProductChange) (Product, error) { return f.UpdateProduct(t.Context(), want.PublicID, c) }

	// Cada cambio toca solo lo suyo.
	for _, tt := range []struct {
		name   string
		change ProductChange
		apply  func()
	}{
		{"nada", ProductChange{}, func() {}},
		{"nombre", ProductChange{Name: ptr(" Catálogo  A15 5G ")}, func() { want.Name = "Catálogo A15 5G" }},
		{"solo mayúsculas del propio", ProductChange{Name: ptr("CATÁLOGO A15 5G")}, func() { want.Name = "CATÁLOGO A15 5G" }},
		{"categoría", ProductChange{CategoryID: &f.micas.PublicID}, func() { want.CategoryID = f.micas.PublicID }},
		{"marca", ProductChange{BrandID: brand(xiaomi.PublicID)}, func() { want.BrandID = &xiaomi.PublicID }},
		{"sin marca", ProductChange{BrandID: &uuid.NullUUID{}}, func() { want.BrandID = nil }},
		{"otra vez con marca", ProductChange{BrandID: brand(f.samsung.PublicID)}, func() { want.BrandID = &f.samsung.PublicID }},
		{"impuesto", ProductChange{TaxClassID: &f.zeroRate.PublicID}, func() { want.TaxClassID = f.zeroRate.PublicID }},
		{"sin exigir cliente", ProductChange{RequiresCustomer: ptr(false)}, func() { want.RequiresCustomer = false }},
		{"desactivar", ProductChange{IsActive: ptr(false)}, func() { want.IsActive = false }},
		{"corregir uno desactivado", ProductChange{Name: ptr("Galaxy A15")}, func() { want.Name = "Galaxy A15" }},
		{"reactivar", ProductChange{IsActive: ptr(true)}, func() { want.IsActive = true }},
	} {
		got, err := update(tt.change)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		tt.apply()
		f.want(got, want)
		f.want(must(f.Product(t.Context(), want.PublicID))(t), want)
	}
	f.want(must(f.Product(t.Context(), other.PublicID))(t), other)

	// Lo que ya tenía se queda aunque lo desactiven, y se puede volver a mandar. A otro producto ya no se le puede poner.
	f.exec("UPDATE categories SET is_active = false WHERE public_id IN ($1, $2)", f.phones.PublicID, f.micas.PublicID)
	f.exec("UPDATE brands SET is_active = false WHERE public_id IN ($1, $2)", f.samsung.PublicID, xiaomi.PublicID)
	f.exec("UPDATE tax_classes SET is_active = false WHERE public_id IN ($1, $2)", f.standard.PublicID, f.zeroRate.PublicID)
	for name, c := range map[string]ProductChange{
		"las que tiene":             {CategoryID: &want.CategoryID, BrandID: brand(*want.BrandID), TaxClassID: &want.TaxClassID},
		"desactivarlo":              {IsActive: ptr(false)},
		"reactivarlo y renombrarlo": {IsActive: ptr(true), Name: ptr("Galaxy A15")},
	} {
		if err := f.attempt(func() error { _, err := update(c); return err }); err != nil {
			t.Errorf("con todo desactivado, %s: %v", name, err)
		}
	}
	for _, tt := range []struct {
		name   string
		change ProductChange
		want   error
	}{
		{"otra categoría desactivada", ProductChange{CategoryID: &f.phones.PublicID}, ErrCategoryInactive},
		{"otra marca desactivada", ProductChange{BrandID: brand(xiaomi.PublicID)}, ErrBrandInactive},
		{"otro impuesto desactivado", ProductChange{TaxClassID: &f.standard.PublicID}, ErrTaxClassInactive},
		{"categoría que no existe", ProductChange{CategoryID: ptr(uuid.New())}, ErrNotFound},
		{"marca vacía", ProductChange{BrandID: brand(uuid.Nil)}, ErrNotFound},
		{"marca que no existe", ProductChange{BrandID: brand(uuid.New())}, ErrNotFound},
		{"impuesto que no existe", ProductChange{TaxClassID: ptr(uuid.New())}, ErrNotFound},
		{"nombre vacío", ProductChange{Name: ptr("")}, ErrInvalidName},
		{"nombre de 121", ProductChange{Name: ptr(strings.Repeat("ñ", 121))}, ErrInvalidName},
		{"nombre de otro de la marca", ProductChange{Name: ptr("galaxy a16")}, ErrProductTaken},
	} {
		if err := f.attempt(func() error { _, err := update(tt.change); return err }); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
	}
	// Uno desactivado ocupa su nombre: se reactiva ese en lugar de registrar otro.
	f.exec("UPDATE products SET is_active = false WHERE public_id = $1", other.PublicID)
	if err := f.attempt(func() error { _, err := update(ProductChange{Name: &other.Name}); return err }); !errors.Is(err, ErrProductTaken) {
		t.Errorf("nombre de uno desactivado: %v", err)
	}
	if _, err := f.UpdateProduct(t.Context(), uuid.New(), ProductChange{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("producto que no existe: %v", err)
	}
	if _, err := f.Product(t.Context(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("ver uno que no existe: %v", err)
	}
	f.want(must(f.Product(t.Context(), want.PublicID))(t), want)
}

func TestVariants(t *testing.T) {
	f := setup(t)
	product := f.create(f.phone("Galaxy A15"))
	sku := f.skus(1)[0]
	want := must(f.CreateVariant(t.Context(), product.PublicID, NewVariant{
		Name: " 256 GB  negro ", Barcode: " CATALOGO-0022 ", Condition: "new", Tracking: "unit", WarrantyDays: 365,
	}))(t)
	f.want(want, Variant{want.PublicID, sku, "256 GB negro", "CATALOGO-0022", "new", "unit", 365, true})
	// Va después de la que ya tenía, y a ninguna otra le pasa nada.
	list := func() []Variant { return must(f.Product(t.Context(), product.PublicID))(t).Variants }
	f.want(list(), []Variant{product.Variants[0], want})

	update := func(c VariantChange) (Variant, error) { return f.UpdateVariant(t.Context(), want.PublicID, c) }
	for _, tt := range []struct {
		name   string
		change VariantChange
		apply  func()
	}{
		{"nada", VariantChange{}, func() {}},
		{"nombre", VariantChange{Name: ptr(" 256 GB  gris ")}, func() { want.Name = "256 GB gris" }},
		{"sin nombre", VariantChange{Name: ptr(" ")}, func() { want.Name = "" }},
		{"otra vez con nombre", VariantChange{Name: ptr("256 GB")}, func() { want.Name = "256 GB" }},
		{"código", VariantChange{Barcode: ptr(" CATALOGO-0039 ")}, func() { want.Barcode = "CATALOGO-0039" }},
		{"sin código", VariantChange{Barcode: ptr("")}, func() { want.Barcode = "" }},
		{"garantía", VariantChange{WarrantyDays: ptr(int32(90))}, func() { want.WarrantyDays = 90 }},
		{"cómo se cuenta, sin existencias", VariantChange{Tracking: ptr("quantity")}, func() { want.Tracking = "quantity" }},
		{"open box de una vez", VariantChange{Condition: ptr("open_box"), Tracking: ptr("unit"), WarrantyDays: ptr(int32(0))}, func() {
			want.Condition, want.Tracking, want.WarrantyDays = "open_box", "unit", 0
		}},
		{"el nombre de la nueva, que es otra condición", VariantChange{Name: ptr("128 GB azul")}, func() { want.Name = "128 GB azul" }},
		{"desactivar", VariantChange{IsActive: ptr(false)}, func() { want.IsActive = false }},
		{"reactivar", VariantChange{IsActive: ptr(true)}, func() { want.IsActive = true }},
	} {
		got, err := update(tt.change)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		tt.apply()
		f.want(got, want)
		f.want(list(), []Variant{product.Variants[0], want})
	}

	// Corregir la primera no la manda al final.
	if _, err := f.UpdateVariant(t.Context(), product.Variants[0].PublicID, VariantChange{Barcode: ptr("CATALOGO-0001"), IsActive: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 2 || got[0].PublicID != product.Variants[0].PublicID {
		t.Errorf("orden de las presentaciones = %+v", got)
	}
	for _, tt := range []struct {
		name   string
		change VariantChange
		want   error
	}{
		// La otra está desactivada: conserva su nombre y su código.
		{"el nombre y la condición de otra", VariantChange{Condition: ptr("new")}, ErrVariantTaken},
		{"el código de otra", VariantChange{Barcode: ptr("CATALOGO-0001")}, ErrBarcodeTaken},
		{"garantía en un open box", VariantChange{WarrantyDays: ptr(int32(30))}, ErrOpenBox},
		{"open box por cantidad", VariantChange{Tracking: ptr("quantity")}, ErrOpenBox},
		{"código corto", VariantChange{Barcode: ptr("123")}, ErrInvalidBarcode},
		{"código de 65", VariantChange{Barcode: ptr(strings.Repeat("9", 65))}, ErrInvalidBarcode},
		{"nombre de 61", VariantChange{Name: ptr(strings.Repeat("ñ", 61))}, ErrInvalidName},
	} {
		if err := f.attempt(func() error {
			v := NewVariant{Name: want.Name, Condition: want.Condition, Tracking: want.Tracking}
			// La misma regla al agregar otra igual a la primera.
			set(&v.Name, tt.change.Name)
			set(&v.Barcode, tt.change.Barcode)
			set(&v.Condition, tt.change.Condition)
			set(&v.Tracking, tt.change.Tracking)
			set(&v.WarrantyDays, tt.change.WarrantyDays)
			f.exec("DELETE FROM product_variants WHERE public_id = $1", want.PublicID)
			_, err := f.CreateVariant(t.Context(), product.PublicID, v)
			return err
		}); !errors.Is(err, tt.want) {
			t.Errorf("al agregarla, %s: %v, se esperaba %v", tt.name, err, tt.want)
		}
		if err := f.attempt(func() error { _, err := update(tt.change); return err }); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
	}
	if _, err := f.UpdateVariant(t.Context(), uuid.New(), VariantChange{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("cambiar una que no existe: %v", err)
	}
	if _, err := f.CreateVariant(t.Context(), uuid.New(), NewVariant{Condition: "new", Tracking: "none"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("agregarla a un producto que no existe: %v", err)
	}
}

// Un celular registrado «por cantidad» se corrige solo mientras no haya existencias. Lo demás se corrige siempre.
func TestTrackingWithStock(t *testing.T) {
	f := setup(t)
	f.exec("WITH b AS (INSERT INTO branches (name) VALUES ('Catálogo Centro') RETURNING id) INSERT INTO stock_locations (branch_id, kind) SELECT id, 'sellable' FROM b")
	for tracking, stock := range map[string]string{
		"quantity": "INSERT INTO inventory_balances (location_id, product_variant_id, on_hand) SELECT l.id, v.id, 1",
		"unit":     "INSERT INTO inventory_units (location_id, product_variant_id) SELECT l.id, v.id",
	} {
		p := f.phone("Con existencias " + tracking)
		p.Variants = []NewVariant{{Name: "128 GB", Condition: "new", Tracking: tracking}}
		v := f.create(p).Variants[0]
		f.exec(stock+" FROM product_variants v, stock_locations l JOIN branches b ON b.id = l.branch_id WHERE v.public_id = $1 AND b.name = 'Catálogo Centro'", v.PublicID)
		for _, next := range []string{"unit", "quantity", "none"} {
			var want error
			if next != tracking {
				want = ErrVariantInUse
			}
			if err := f.attempt(func() error {
				_, err := f.UpdateVariant(t.Context(), v.PublicID, VariantChange{Tracking: &next})
				return err
			}); !errors.Is(err, want) {
				t.Errorf("de %s a %s: %v, se esperaba %v", tracking, next, err, want)
			}
		}
		if _, err := f.UpdateVariant(t.Context(), v.PublicID, VariantChange{Name: ptr("256 GB"), WarrantyDays: ptr(int32(30)), IsActive: ptr(false)}); err != nil {
			t.Errorf("corregir lo demás con existencias: %v", err)
		}
	}
}

func TestSearchProducts(t *testing.T) {
	f := setup(t)
	a15 := f.phone("Galaxy A15 Zq")
	a15.Variants[0].Barcode = "8806095zq15"
	a16 := f.phone("Galaxy A16 Zq")
	audio := NewProduct{Name: "Audífonos Zq 100%", CategoryID: f.micas.PublicID, TaxClassID: f.standard.PublicID, Variants: []NewVariant{{Name: "Ñandú_rojo", Condition: "new", Tracking: "quantity"}}}
	audioSKU := f.create(audio).Variants[0].SKU
	// Dos productos: con todas las vocales en uno, una tilde mal emparejada no se notaría.
	for _, name := range []string{"Zmín áéíóúü", "Zmay ÁÉÍÓÚÜ"} {
		f.create(NewProduct{Name: name, CategoryID: f.micas.PublicID, TaxClassID: f.standard.PublicID, Variants: []NewVariant{{Condition: "new", Tracking: "none"}}})
	}
	a16.Variants = append(a16.Variants, NewVariant{Name: "Zqgris", Condition: "new", Tracking: "unit"})
	a16SKU := f.create(a16).Variants[0].SKU
	f.create(a15)
	f.exec("UPDATE products SET is_active = false WHERE name = 'Galaxy A16 Zq'")
	f.exec("UPDATE product_variants SET is_active = false WHERE barcode = '8806095zq15'")
	const all, both = "Audífonos Zq 100%, Galaxy A15 Zq, Galaxy A16 Zq", "Galaxy A15 Zq, Galaxy A16 Zq"
	for search, want := range map[string]string{
		"zq":                 all,
		"zq galaxy":          both,
		"  GALAXY\t zq  a16": "Galaxy A16 Zq",
		"samsung zq":         both,
		"zq celulares":       both,
		"zq azul 128":        both,
		"zq catalogo micas":  "Audífonos Zq 100%",
		"AUDIFONOS zq":       "Audífonos Zq 100%",
		"audífonos ZQ":       "Audífonos Zq 100%",
		"AUDÍFONOS zq":       "Audífonos Zq 100%",
		"zq ñandú":           "Audífonos Zq 100%",
		"zq nandu":           "", // la ñ es otra letra
		"8806095ZQ15":        "Galaxy A15 Zq",
		"zq " + audioSKU:     "Audífonos Zq 100%",
		"zmin aeiouu":        "Zmín áéíóúü",
		"zmín ÁÉÍÓÚÜ":        "Zmín áéíóúü",
		"zmay aeiouu":        "Zmay ÁÉÍÓÚÜ",
		"zmay áéíóúü":        "Zmay ÁÉÍÓÚÜ",
		// También por una presentación que no es la primera.
		"zqgris": "Galaxy A16 Zq",
		// Una palabra no empieza en un dato y termina en otro.
		"100%catálogo":    "",
		"micasñandú":      "",
		"rojo" + audioSKU: "",
		a16SKU + "zqgris": "",
		// Los comodines de LIKE son texto.
		"zq 100%":        "Audífonos Zq 100%",
		"zq a%5":         "",
		"zq _rojo":       "Audífonos Zq 100%",
		"zq a_5":         "",
		"zq xiaomi":      "",
		"zq\x00 a15\xff": "Galaxy A15 Zq",
	} {
		products, more, err := f.Products(t.Context(), search, nil)
		names := make([]string, len(products))
		for i, p := range products {
			names[i] = p.Name
		}
		if got := strings.Join(names, ", "); err != nil || more || got != want {
			t.Errorf("buscar %q: %q, más: %v, %v; se esperaba %q", search, got, more, err, want)
		}
	}
	// Cada uno llega completo, con sus propias presentaciones.
	products, _, err := f.Products(t.Context(), "zq", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range products {
		f.want(p, must(f.Product(t.Context(), p.PublicID))(t))
	}
}

// Las páginas recorren todo una vez y en orden, también entre dos productos con el mismo nombre.
func TestProductPages(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO products (category_id, tax_class_id, name) SELECT c.id, t.id, 'Zqpágina ' || lpad(n::text, 3, '0')
		FROM categories c, tax_classes t, generate_series(100, 1, -1) n WHERE c.public_id = $1 AND t.public_id = $2`, f.micas.PublicID, f.standard.PublicID)
	// El último de la primera página, con otra marca y en mayúsculas.
	f.exec(`INSERT INTO products (category_id, tax_class_id, brand_id, name) SELECT c.id, t.id, b.id, 'ZQPÁGINA 050'
		FROM categories c, tax_classes t, brands b WHERE c.public_id = $1 AND t.public_id = $2 AND b.public_id = $3`, f.micas.PublicID, f.standard.PublicID, f.samsung.PublicID)
	// Corregir uno mueve su fila: el desempate no puede depender de dónde está.
	f.exec("UPDATE products SET requires_customer = true WHERE name = 'Zqpágina 050'")
	page := func(after *uuid.UUID, size int, wantMore bool) []Product {
		t.Helper()
		products, more, err := f.Products(t.Context(), "zqpagina", after)
		if err != nil || len(products) != size || more != wantMore {
			t.Fatalf("%d productos, más: %v, %v; se esperaban %d, más: %v", len(products), more, err, size, wantMore)
		}
		return products
	}
	first := page(nil, 50, true)
	second := page(&first[49].PublicID, 50, true)
	third := page(&second[49].PublicID, 1, false)
	page(&third[0].PublicID, 0, false)
	var names []string
	seen := map[uuid.UUID]bool{}
	for _, p := range slices.Concat(first, second, third) {
		names = append(names, strings.ToLower(p.Name))
		seen[p.PublicID] = true
	}
	if !slices.IsSorted(names) || len(seen) != 101 {
		t.Errorf("%d distintos, en este orden: %q", len(seen), names)
	}
	// Cincuenta justos no anuncian otra página.
	f.exec("DELETE FROM products WHERE name ILIKE 'zqpágina%' AND name > 'Zqpágina 050' OR name = 'ZQPÁGINA 050'")
	page(nil, 50, false)
}
