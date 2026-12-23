package products

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

type fixture struct {
	*Service
	t   *testing.T
	tx  pgx.Tx
	ctx context.Context
	// Lo que ya hay en el catálogo.
	category, brand, tax, product, variant uuid.UUID
}

// setup prepara dos sucursales con una dueña, una cajera y un vendedor en Centro, y alguien sin sucursal.
func setup(t *testing.T) fixture {
	t.Helper()
	tx := dbtest.Begin(t)
	dbtest.InitialRoles(t, tx)
	f := fixture{Service: New(nil).Bind(dbtest.AsPool(t, tx)), t: t, tx: tx, ctx: correlation.Start(t.Context())}
	f.exec("INSERT INTO branches (name) VALUES ('Productos Centro'), ('Productos Norte')")
	f.exec("INSERT INTO employees (full_name, username, password_hash, is_owner) SELECT n, 'productos.' || n, $1, n = 'rosa' FROM unnest(ARRAY['rosa', 'cajera', 'vendedor', 'nadie']) n",
		dbtest.SecretHash("una-clave-larga"))
	f.assign("cajera", "Centro", "cashier")
	f.assign("vendedor", "Centro", "seller")
	f.category = f.insert("categories (name) VALUES ('Productos Celulares')")
	f.brand = f.insert("brands (name) VALUES ('Productos Samsung')")
	if err := tx.QueryRow(t.Context(), "SELECT public_id FROM tax_classes WHERE code = 'standard'").Scan(&f.tax); err != nil {
		t.Fatal(err)
	}
	f.product = f.insert(`products (category_id, brand_id, tax_class_id, name)
		SELECT c.id, b.id, t.id, 'Productos A15' FROM categories c, brands b, tax_classes t WHERE c.public_id = $1 AND b.public_id = $2 AND t.public_id = $3`, f.category, f.brand, f.tax)
	f.variant = f.insert("product_variants (product_id, sku, name, tracking) SELECT id, 'PRODUCTOS-1', '128 GB', 'unit' FROM products WHERE public_id = $1", f.product)
	return f
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	tag, err := f.tx.Exec(f.t.Context(), sql, args...)
	if err != nil || tag.RowsAffected() == 0 {
		f.t.Fatalf("%d filas: %s: %v", tag.RowsAffected(), sql, err)
	}
}

func (f fixture) insert(into string, args ...any) (id uuid.UUID) {
	f.t.Helper()
	if err := f.tx.QueryRow(f.t.Context(), "INSERT INTO "+into+" RETURNING public_id", args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", into, err)
	}
	return id
}

func (f fixture) assign(person, branch, role string) {
	f.t.Helper()
	f.exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = 'productos.' || $1 AND b.name = 'Productos ' || $2 AND r.code = $3",
		person, branch, role)
}

func (f fixture) session(name string) (s identity.Session) {
	f.t.Helper()
	if err := f.tx.QueryRow(f.t.Context(), "SELECT id, public_id, is_owner FROM employees WHERE username = 'productos.' || $1", name).
		Scan(&s.EmployeeID, &s.EmployeePublicID, &s.IsOwner); err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f fixture) state() (s string) {
	f.t.Helper()
	if err := f.tx.QueryRow(f.t.Context(), `SELECT concat_ws(' | ',
		(SELECT string_agg(c::text, ' ' ORDER BY id) FROM categories c), (SELECT string_agg(b::text, ' ' ORDER BY id) FROM brands b),
		(SELECT string_agg(p::text, ' ' ORDER BY id) FROM products p), (SELECT string_agg(v::text, ' ' ORDER BY id) FROM product_variants v))`).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// undo ejecuta fn y deshace sus cambios.
func (f fixture) undo(fn func()) {
	f.t.Helper()
	if _, err := f.tx.Exec(f.t.Context(), "SAVEPOINT undo"); err != nil {
		f.t.Fatal(err)
	}
	fn()
	if _, err := f.tx.Exec(f.t.Context(), "ROLLBACK TO SAVEPOINT undo"); err != nil {
		f.t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

// change es un cambio del catálogo y la línea que deja en el historial: {por} es quien lo hace, {id} el objeto y {sku} su SKU.
type change struct {
	name, history string
	do            func(*Service, identity.Session) (uuid.UUID, error)
}

func (f fixture) changes() []change {
	group := func(g catalog.Group, err error) (uuid.UUID, error) { return g.PublicID, err }
	product := func(p catalog.Product, err error) (uuid.UUID, error) { return p.PublicID, err }
	variant := func(v catalog.Variant, err error) (uuid.UUID, error) { return v.PublicID, err }
	return []change{
		{"crear categoría", `category.create succeeded {por} category={id} {"name": "Productos Micas"}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return group(s.CreateCategory(f.ctx, who, " Productos  Micas "))
			}},
		{"cambiar categoría", `category.update succeeded {por} category={id} {"name": "Productos Teléfonos", "is_active": false}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return group(s.UpdateCategory(f.ctx, who, f.category, catalog.GroupChange{Name: ptr(" Productos  Teléfonos "), IsActive: ptr(false)}))
			}},
		{"crear marca", `brand.create succeeded {por} brand={id} {"name": "Productos Xiaomi"}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return group(s.CreateBrand(f.ctx, who, " Productos  Xiaomi "))
			}},
		{"cambiar marca", `brand.update succeeded {por} brand={id} {"is_active": false}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return group(s.UpdateBrand(f.ctx, who, f.brand, catalog.GroupChange{IsActive: ptr(false)}))
			}},
		{"registrar producto", `product.create succeeded {por} product={id} {"id": "{id}", "name": "Productos A16", "brand_id": "` + f.brand.String() + `", "variants": [{"id": "{presentación}", "sku": "{sku}", "name": "", "barcode": "PRODUCTOS-002", "tracking": "unit", "condition": "new", "is_active": true, "warranty_days": 0}], ` +
			`"is_active": true, "category_id": "` + f.category.String() + `", "tax_class_id": "` + f.tax.String() + `", "requires_customer": false}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return product(s.CreateProduct(f.ctx, who, catalog.NewProduct{
					Name: "Productos A16", CategoryID: f.category, BrandID: &f.brand, TaxClassID: f.tax, Variants: []catalog.NewVariant{{Barcode: "PRODUCTOS-002", Condition: "new", Tracking: "unit"}},
				}))
			}},
		{"cambiar producto", `product.update succeeded {por} product={id} {"name": "Productos A15 5G", "brand_id": "` + f.brand.String() + `", "is_active": false, ` +
			`"category_id": "` + f.category.String() + `", "tax_class_id": "` + f.tax.String() + `", "requires_customer": true}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return product(s.UpdateProduct(f.ctx, who, f.product, catalog.ProductChange{
					Name: ptr(" Productos  A15 5G "), CategoryID: &f.category, BrandID: &uuid.NullUUID{UUID: f.brand, Valid: true}, TaxClassID: &f.tax,
					RequiresCustomer: ptr(true), IsActive: ptr(false),
				}))
			}},
		{"quitar la marca", `product.update succeeded {por} product={id} {"brand_id": null}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return product(s.UpdateProduct(f.ctx, who, f.product, catalog.ProductChange{BrandID: &uuid.NullUUID{}}))
			}},
		{"agregar presentación", `variant.create succeeded {por} variant={id} {"id": "{id}", "sku": "{sku}", "name": "256 GB", "tracking": "unit", "condition": "new", "is_active": true, "warranty_days": 0}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return variant(s.CreateVariant(f.ctx, who, f.product, catalog.NewVariant{Name: " 256  GB ", Condition: "new", Tracking: "unit"}))
			}},
		{"cambiar presentación", `variant.update succeeded {por} variant={id} {"name": "256 GB", "barcode": "PRODUCTOS-001", "tracking": "quantity", "condition": "new", "is_active": false, "warranty_days": 90}`,
			func(s *Service, who identity.Session) (uuid.UUID, error) {
				return variant(s.UpdateVariant(f.ctx, who, f.variant, catalog.VariantChange{
					Name: ptr(" 256  GB "), Barcode: ptr(" PRODUCTOS-001 "), Condition: ptr("new"), Tracking: ptr("quantity"), WarrantyDays: ptr(int32(90)), IsActive: ptr(false),
				}))
			}},
	}
}

// Quien puede cambia el catálogo y queda anotado exactamente qué. A quien no, se le rechaza todo, sin cambiar nada, y el
// rechazo también se anota.
func TestChangesByPerson(t *testing.T) {
	f := setup(t)
	for _, tt := range []struct {
		name, person string
		prepare      func()
		can          bool
	}{
		{"la dueña", "rosa", func() {}, true},
		{"la cajera", "cajera", func() {}, true},
		{"quien vende", "vendedor", func() {}, false},
		{"alguien sin sucursal", "nadie", func() {}, false},
		// El catálogo es de todas las sucursales: basta el permiso en una.
		{"quien vende en Centro y es cajero en Norte", "vendedor", func() { f.assign("vendedor", "Norte", "cashier") }, true},
		{"quien es cajero en una sucursal desactivada", "vendedor", func() {
			f.assign("vendedor", "Norte", "cashier")
			f.exec("UPDATE branches SET is_active = false WHERE name = 'Productos Norte'")
		}, false},
		// El permiso es del puesto y la dueña lo da o lo quita.
		{"una cajera sin el permiso", "cajera", func() { f.exec("DELETE FROM role_permissions WHERE permission_code = 'catalog.edit'") }, false},
		{"una cajera que solo conserva este permiso", "cajera", func() { f.exec("DELETE FROM role_permissions WHERE permission_code <> 'catalog.edit'") }, true},
		{"quien vende, con el permiso", "vendedor", func() {
			f.exec("INSERT INTO role_permissions (role_id, permission_code) SELECT id, 'catalog.edit' FROM roles WHERE code = 'seller'")
		}, true},
	} {
		for _, c := range f.changes() {
			f.undo(func() {
				tt.prepare()
				who := f.session(tt.person)
				before := f.state()
				id, err := c.do(f.Service, who)
				history := dbtest.History(f.ctx, t, f.tx)
				by := "por=" + strconv.FormatInt(who.EmployeeID, 10)
				if !tt.can {
					if !errors.Is(err, access.ErrForbidden) || f.state() != before {
						t.Errorf("%s, %s: %v, o el catálogo cambió", tt.name, c.name, err)
					}
					action, _, _ := strings.Cut(c.history, " ")
					want := action + " denied forbidden " + by
					// Al crear todavía no hay de qué objeto hablar.
					if kind, verb, _ := strings.Cut(action, "."); verb == "update" {
						want += " " + kind + "=" + map[string]uuid.UUID{"category": f.category, "brand": f.brand, "product": f.product, "variant": f.variant}[kind].String()
					}
					if !slices.Equal(history, []string{want}) {
						t.Errorf("%s, %s: historial %q, se esperaba %q", tt.name, c.name, history, want)
					}
					return
				}
				if err != nil || f.state() == before {
					t.Errorf("%s, %s: %v, o el catálogo no cambió", tt.name, c.name, err)
					return
				}
				var first uuid.UUID
				var sku string
				if strings.Contains(c.history, "{sku}") {
					if err := f.tx.QueryRow(t.Context(), "SELECT v.public_id, v.sku FROM product_variants v JOIN products p ON p.id = v.product_id WHERE $1 IN (v.public_id, p.public_id)", id).Scan(&first, &sku); err != nil {
						t.Fatal(err)
					}
				}
				want := strings.NewReplacer("{por}", by, "{id}", id.String(), "{presentación}", first.String(), "{sku}", sku).Replace(c.history)
				if !slices.Equal(history, []string{want}) {
					t.Errorf("%s, %s: historial\n%q\nse esperaba\n%q", tt.name, c.name, history, want)
				}
			})
		}
	}
}

// Sin auditoría no hay cambio: todo se revierte.
func TestLateFailureRollsBack(t *testing.T) {
	f := setup(t)
	broken := New(nil).Bind(dbtest.FailingAudit{Tx: f.tx})
	before := f.state()
	for _, who := range []string{"rosa", "vendedor"} {
		for _, c := range f.changes() {
			// A quien no puede tampoco se le responde un rechazo que no quedó anotado.
			if _, err := c.do(broken, f.session(who)); !errors.Is(err, dbtest.ErrAudit) || f.state() != before {
				t.Errorf("%s, %s: %v, o el catálogo cambió", who, c.name, err)
			}
		}
	}
}

// Un producto con una presentación que no se puede guardar no queda a medias, y un error no se anota como un cambio.
func TestErrorsChangeNothing(t *testing.T) {
	f := setup(t)
	owner, before := f.session("rosa"), f.state()
	for name, tt := range map[string]struct {
		do   func() error
		want error
	}{
		"segunda presentación repetida": {func() error {
			_, err := f.CreateProduct(f.ctx, owner, catalog.NewProduct{Name: "Productos A16", CategoryID: f.category, TaxClassID: f.tax, Variants: []catalog.NewVariant{
				{Name: "128 GB", Condition: "new", Tracking: "unit"}, {Name: "128 gb", Condition: "new", Tracking: "unit"},
			}})
			return err
		}, catalog.ErrVariantTaken},
		"categoría que no existe": {func() error {
			_, err := f.UpdateCategory(f.ctx, owner, uuid.New(), catalog.GroupChange{IsActive: ptr(false)})
			return err
		}, catalog.ErrNotFound},
		"marca repetida": {func() error { _, err := f.CreateBrand(f.ctx, owner, "PRODUCTOS samsung"); return err }, catalog.ErrBrandTaken},
	} {
		if err := tt.do(); !errors.Is(err, tt.want) || f.state() != before {
			t.Errorf("%s: %v, se esperaba %v sin cambiar nada", name, err, tt.want)
		}
	}
	if history := dbtest.History(f.ctx, t, f.tx); len(history) != 0 {
		t.Errorf("historial = %q", history)
	}
}

// Las demás pruebas enlazan el servicio a su transacción. Esta lo usa como producción, sobre el pool.
func TestNew(t *testing.T) {
	s := New(dbtest.Pool(t))
	owner := identity.Session{Person: identity.Person{IsOwner: true}}
	if _, err := s.UpdateProduct(t.Context(), owner, uuid.New(), catalog.ProductChange{}); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("cambiar un producto que no existe: %v", err)
	}
	if _, err := s.Product(t.Context(), uuid.New()); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("ver un producto que no existe: %v", err)
	}
}
