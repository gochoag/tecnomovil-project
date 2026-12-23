package httpapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func (s server) want(got object, want object) {
	s.t.Helper()
	delete(got, "$schema") // lo agrega Huma
	if !reflect.DeepEqual(got, want) {
		s.t.Errorf("%v\nse esperaba\n%v", got, want)
	}
}

// Las categorías, las marcas y los impuestos viajan con estas claves y ninguna más.
func TestGroupsOverHTTP(t *testing.T) {
	s := newShop(t)
	cashier := s.signIn("cajero")
	find := func(path, key, id string) object {
		t.Helper()
		list, _ := decode[object](t, s.call("GET", path, cashier, ""), http.StatusOK)[key].([]any)
		i := slices.IndexFunc(list, func(g any) bool { return g.(object)["id"] == id })
		if i < 0 {
			t.Fatalf("%s: falta %s en %v", path, id, list)
		}
		return list[i].(object)
	}
	for _, kind := range []struct{ path, key, table string }{{"/categories", "categories", "categories"}, {"/brands", "brands", "brands"}} {
		created := decode[object](t, s.call("POST", kind.path, cashier, `{"name":" Http  Nueva "}`), http.StatusCreated)
		id := s.publicID(kind.table + " WHERE name = 'Http Nueva'").String()
		want := object{"id": id, "name": "Http Nueva", "is_active": true}
		s.want(created, want)
		for _, tt := range []struct {
			body, key string
			value     any
		}{
			{`{"is_active":false}`, "is_active", false}, {`{"name":" Http  Otra "}`, "name", "Http Otra"}, {`{}`, "name", "Http Otra"},
			{`{"name":null,"is_active":null}`, "name", "Http Otra"}, {`{"is_active":true}`, "is_active", true},
		} {
			want[tt.key] = tt.value
			s.want(decode[object](t, s.call("PATCH", kind.path+"/"+id, cashier, tt.body), http.StatusOK), want)
			s.want(find(kind.path, kind.key, id), want)
		}
	}
	// En una tienda nueva todavía no hay ninguna: una lista vacía, no nula.
	if got := newGroupBodies(nil); got == nil {
		t.Error("sin categorías la lista sale nula")
	}
	id := s.publicID("tax_classes WHERE code = 'standard'").String()
	var name string
	if err := s.tx.QueryRow(t.Context(), "SELECT name FROM tax_classes WHERE code = 'standard'").Scan(&name); err != nil {
		t.Fatal(err)
	}
	s.want(find("/tax-classes", "tax_classes", id), object{"id": id, "name": name, "is_active": true})
}

func TestProductOverHTTP(t *testing.T) {
	s := newShop(t)
	cashier := s.signIn("cajero")
	sku := func(id any) (sku string) {
		t.Helper()
		if err := s.tx.QueryRow(t.Context(), "SELECT sku FROM product_variants WHERE public_id = $1", id).Scan(&sku); err != nil {
			t.Fatal(err)
		}
		return sku
	}
	created := decode[object](t, s.call("POST", "/products", cashier, s.expand(`{"name":" Http  A16 ","category_id":"{categoría}","brand_id":"{marca}","tax_class_id":"{impuesto}","requires_customer":true,
		"variants":[{"name":"128 GB azul","barcode":"HTTP-0000001","condition":"new","tracking":"unit","warranty_days":365},{"name":"128 GB azul","condition":"open_box","tracking":"unit"},{"name":"Funda","tracking":"quantity"}]}`)), http.StatusCreated)
	id := s.publicID("products WHERE name = 'Http A16'").String()
	variants, _ := created["variants"].([]any)
	if len(variants) != 3 {
		t.Fatalf("creado = %v", created)
	}
	ids := make([]string, 3)
	for i, name := range []string{"condition = 'new' AND name = '128 GB azul'", "condition = 'open_box'", "name = 'Funda'"} {
		ids[i] = s.publicID("product_variants WHERE product_id = (SELECT id FROM products WHERE name = 'Http A16') AND " + name).String()
	}
	blue := object{"id": ids[0], "sku": sku(ids[0]), "name": "128 GB azul", "barcode": "HTTP-0000001", "condition": "new", "tracking": "unit", "warranty_days": 365., "is_active": true}
	openBox := object{"id": ids[1], "sku": sku(ids[1]), "name": "128 GB azul", "condition": "open_box", "tracking": "unit", "warranty_days": 0., "is_active": true}
	// Sin decirlo, es nueva y sin garantía.
	cover := object{"id": ids[2], "sku": sku(ids[2]), "name": "Funda", "condition": "new", "tracking": "quantity", "warranty_days": 0., "is_active": true}
	want := object{
		"id": id, "name": "Http A16", "category_id": s.expand("{categoría}"), "brand_id": s.expand("{marca}"), "tax_class_id": s.expand("{impuesto}"),
		"requires_customer": true, "is_active": true, "variants": []any{blue, openBox, cover},
	}
	s.want(created, want)
	path := "/products/" + id
	get := func() object { t.Helper(); return decode[object](t, s.call("GET", path, cashier, ""), http.StatusOK) }
	s.want(get(), want)

	s.exec("INSERT INTO categories (name) VALUES ('Http Micas')")
	micas := s.publicID("categories WHERE name = 'Http Micas'").String()
	zero := s.publicID("tax_classes WHERE code = 'zero'").String()
	for _, tt := range []struct {
		body   string
		change func()
	}{
		{`{}`, func() {}},
		{`{"name":null,"category_id":null,"brand_id":null,"tax_class_id":null,"requires_customer":null,"is_active":null}`, func() {}},
		{`{"name":" Http  A16 5G "}`, func() { want["name"] = "Http A16 5G" }},
		{`{"category_id":"` + micas + `"}`, func() { want["category_id"] = micas }},
		{`{"tax_class_id":"` + zero + `"}`, func() { want["tax_class_id"] = zero }},
		{`{"brand_id":""}`, func() { delete(want, "brand_id") }},
		{`{"brand_id":"{marca}"}`, func() { want["brand_id"] = s.expand("{marca}") }},
		{`{"requires_customer":false}`, func() { want["requires_customer"] = false }},
		{`{"is_active":false}`, func() { want["is_active"] = false }},
	} {
		tt.change()
		s.want(decode[object](t, s.call("PATCH", path, cashier, s.expand(tt.body)), http.StatusOK), want)
		s.want(get(), want)
	}

	// Una presentación llega sola, con las mismas claves que dentro de su producto.
	added := decode[object](t, s.call("POST", path+"/variants", cashier, `{"name":" 256  GB ","barcode":"HTTP-0000002","condition":"new","tracking":"unit","warranty_days":90}`), http.StatusCreated)
	addedID := s.publicID("product_variants WHERE barcode = 'HTTP-0000002'").String()
	black := object{"id": addedID, "sku": sku(addedID), "name": "256 GB", "barcode": "HTTP-0000002", "condition": "new", "tracking": "unit", "warranty_days": 90., "is_active": true}
	want["variants"] = []any{blue, openBox, cover, black}
	s.want(added, black)
	s.want(get(), want)
	for _, tt := range []struct {
		body   string
		change func()
	}{
		{`{}`, func() {}},
		{`{"name":null,"barcode":null,"condition":null,"tracking":null,"warranty_days":null,"is_active":null}`, func() {}},
		{`{"name":""}`, func() { black["name"] = "" }},
		{`{"name":"256 GB negro"}`, func() { black["name"] = "256 GB negro" }},
		{`{"barcode":"HTTP-0000003"}`, func() { black["barcode"] = "HTTP-0000003" }},
		{`{"barcode":""}`, func() { delete(black, "barcode") }},
		{`{"tracking":"quantity"}`, func() { black["tracking"] = "quantity" }},
		{`{"warranty_days":0}`, func() { black["warranty_days"] = 0. }},
		{`{"condition":"open_box","tracking":"unit"}`, func() { black["condition"], black["tracking"] = "open_box", "unit" }},
		{`{"is_active":false}`, func() { black["is_active"] = false }},
	} {
		tt.change()
		s.want(decode[object](t, s.call("PATCH", "/variants/"+addedID, cashier, tt.body), http.StatusOK), black)
		s.want(get(), want)
	}
}

func TestSearchProductsOverHTTP(t *testing.T) {
	s := newShop(t)
	seller := s.signIn("empleado")
	s.exec(`INSERT INTO products (category_id, tax_class_id, name) SELECT c.id, t.id, 'Zqhttp ' || lpad(n::text, 3, '0')
		FROM categories c, tax_classes t, generate_series(1, 51) n WHERE c.name = 'Http Celulares' AND t.code = 'standard'`)
	list := func(query string) (names []string, body object) {
		t.Helper()
		body = decode[object](t, s.call("GET", "/products?"+query, seller, ""), http.StatusOK)
		products, ok := body["products"].([]any)
		if !ok {
			t.Fatalf("productos = %v", body)
		}
		for _, p := range products {
			names = append(names, p.(object)["name"].(string))
		}
		return names, body
	}
	first, page := list("search=zqhttp")
	last := s.publicID("products WHERE name = 'Zqhttp 050'").String()
	if len(first) != 50 || first[0] != "Zqhttp 001" || page["next"] != last {
		t.Errorf("primera página: %d desde %v, next = %v, se esperaba %s", len(first), first[:1], page["next"], last)
	}
	second, page := list("search=zqhttp&after=" + last)
	if _, more := page["next"]; more || !slices.Equal(second, []string{"Zqhttp 051"}) {
		t.Errorf("segunda página: %v", page)
	}
	s.want(page["products"].([]any)[0].(object), object{
		"id": s.publicID("products WHERE name = 'Zqhttp 051'").String(), "name": "Zqhttp 051", "category_id": s.expand("{categoría}"),
		"tax_class_id": s.expand("{impuesto}"), "requires_customer": false, "is_active": true, "variants": []any{},
	})
	if names, page := list("search=" + url.QueryEscape("HTTP samsung  128")); !slices.Equal(names, []string{"Http A15"}) || page["next"] != nil {
		t.Errorf("buscar por marca y presentación: %v", page)
	}
	// Una lista vacía, no nula: el cliente la recorre sin preguntar.
	_, page = list("search=zqhttp-nada")
	s.want(page, object{"products": []any{}})
	if names, _ := list(""); len(names) != 50 {
		t.Errorf("sin buscar: %d productos", len(names))
	}
	for query, want := range map[string]string{
		"search=" + strings.Repeat("a", 101): "422 unprocessable_entity",
		"search=" + strings.Repeat("a", 100): "200",
		"search=%00%ff":                      "200",
		"after=1":                            "422 unprocessable_entity",
	} {
		if got := s.answer(s.call("GET", "/products?"+query, seller, "")); got != want {
			t.Errorf("%s: %s, se esperaba %s", query, got, want)
		}
	}
}

// Cada error del catálogo llega con su código, nunca como un fallo interno.
func TestCatalogErrors(t *testing.T) {
	s := newShop(t)
	cashier := s.signIn("cajero")
	s.exec("INSERT INTO categories (name, is_active) VALUES ('Http Vieja', false)")
	s.exec("INSERT INTO brands (name, is_active) VALUES ('Http Vieja', false)")
	s.exec("INSERT INTO product_variants (product_id, sku, name, tracking, barcode) SELECT id, 'HTTP-2', '256 GB', 'unit', 'HTTP-0000001' FROM products WHERE name = 'Http A15'")
	oldCategory, oldBrand := s.publicID("categories WHERE name = 'Http Vieja'").String(), s.publicID("brands WHERE name = 'Http Vieja'").String()
	// product arma un producto válido y le cambia lo que se diga, a él y a su presentación.
	product := func(changes, variant object) string {
		t.Helper()
		first := object{"tracking": "unit"}
		maps.Copy(first, variant)
		body := object{"name": "Http A16", "category_id": "{categoría}", "tax_class_id": "{impuesto}", "variants": []object{first}}
		maps.Copy(body, changes)
		text, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	numbered := func(n int) []object {
		variants := make([]object, n)
		for i := range variants {
			variants[i] = object{"name": strconv.Itoa(i), "tracking": "none"}
		}
		return variants
	}
	const invalid = "422 unprocessable_entity"
	for _, tt := range []struct{ method, path, body, want string }{
		{"POST", "/products", product(nil, nil), "201"},
		{"POST", "/categories", `{"name":" "}`, "422 invalid_name"},
		{"POST", "/categories", `{"name":"Mi\u0000cas"}`, "422 invalid_name"},
		{"POST", "/categories", `{}`, invalid},
		{"PATCH", "/categories/{categoría}", `{"name":"http VIEJA"}`, "409 category_name_taken"},
		{"PATCH", "/categories/1", `{"name":"Micas"}`, invalid},
		{"POST", "/brands", `{"name":""}`, "422 invalid_name"},
		{"PATCH", "/brands/{marca}", `{"name":"http VIEJA"}`, "409 brand_name_taken"},
		{"PATCH", "/brands/{marca}", `{"id":"{nada}"}`, invalid},
		{"POST", "/products", product(object{"name": ""}, nil), "422 invalid_name"},
		{"POST", "/products", product(object{"name": "HTTP a15", "brand_id": "{marca}"}, nil), "409 product_name_taken"},
		{"POST", "/products", product(object{"category_id": oldCategory}, nil), "409 category_inactive"},
		{"POST", "/products", product(object{"brand_id": oldBrand}, nil), "409 brand_inactive"},
		{"POST", "/products", product(object{"brand_id": ""}, nil), invalid},
		{"POST", "/products", product(object{"variants": []object{}}, nil), invalid},
		{"POST", "/products", product(object{"variants": nil}, nil), invalid},
		{"POST", "/products", product(object{"variants": numbered(51)}, nil), invalid},
		{"POST", "/products", product(object{"variants": numbered(50)}, nil), "201"},
		{"POST", "/products", product(object{"brand_id": uuid.Nil}, nil), "404 not_found"},
		{"POST", "/products", product(object{"is_active": false}, nil), invalid},
		{"POST", "/products", `{"name":"Http A16","category_id":"{categoría}","variants":[{"tracking":"unit"}]}`, invalid},
		{"POST", "/products", `{"name":"Http A16","tax_class_id":"{impuesto}","variants":[{"tracking":"unit"}]}`, invalid},
		{"POST", "/products", product(nil, object{"tracking": "none"}), "201"},
		// El SKU lo pone el sistema.
		{"POST", "/products", product(nil, object{"sku": "MIO-1"}), invalid},
		{"POST", "/products", product(nil, object{"barcode": "HTTP-0000001"}), "409 barcode_taken"},
		{"POST", "/products", product(nil, object{"barcode": "123"}), "422 invalid_barcode"},
		{"POST", "/products", product(nil, object{"barcode": "7860\x000001"}), "422 invalid_barcode"},
		{"POST", "/products", product(nil, object{"condition": "open_box", "warranty_days": 30}), "422 invalid_open_box"},
		{"POST", "/products", product(nil, object{"condition": "used"}), invalid},
		{"POST", "/products", product(nil, object{"tracking": "weight"}), invalid},
		{"POST", "/products", product(nil, object{"warranty_days": -1}), invalid},
		{"POST", "/products", product(nil, object{"warranty_days": 3650}), "201"},
		{"POST", "/products", product(nil, object{"warranty_days": 3651}), invalid},
		{"PATCH", "/products/{producto}", `{"category_id":"` + oldCategory + `"}`, "409 category_inactive"},
		{"PATCH", "/products/{producto}", `{"category_id":""}`, invalid},
		{"PATCH", "/products/{producto}", `{"brand_id":"` + oldBrand + `"}`, "409 brand_inactive"},
		{"PATCH", "/products/{producto}", `{"brand_id":"{nada}"}`, "404 not_found"},
		{"PATCH", "/products/{producto}", `{"brand_id":"` + uuid.Nil.String() + `"}`, "404 not_found"},
		{"PATCH", "/products/{producto}", `{"brand_id":"samsung"}`, invalid},
		{"PATCH", "/products/{producto}", `{"variants":[]}`, invalid},
		{"GET", "/products/1", "", invalid},
		{"POST", "/products/{producto}/variants", `{"name":"128 gb","tracking":"unit"}`, "409 variant_name_taken"},
		{"POST", "/products/{producto}/variants", `{"name":"512 GB"}`, invalid},
		{"PATCH", "/variants/{presentación}", `{"name":"256 gb"}`, "409 variant_name_taken"},
		{"PATCH", "/variants/{presentación}", `{"barcode":"HTTP-0000001"}`, "409 barcode_taken"},
		{"PATCH", "/variants/{presentación}", `{"sku":"MIO-1"}`, invalid},
		{"PATCH", "/variants/{presentación}", `{"condition":"used"}`, invalid},
		{"PATCH", "/variants/{presentación}", `{"tracking":""}`, invalid},
		{"PATCH", "/variants/{presentación}", `{"tracking":"none","condition":"new"}`, "200"},
		{"PATCH", "/variants/{presentación}", `{"warranty_days":-1}`, invalid},
		{"PATCH", "/variants/{presentación}", `{"warranty_days":3650}`, "200"},
		{"PATCH", "/variants/{presentación}", `{"warranty_days":3651}`, invalid},
	} {
		s.attempt(func() {
			if got := s.answer(s.call(tt.method, s.expand(tt.path), cashier, s.expand(tt.body))); got != tt.want {
				t.Errorf("%s %s %s: %s, se esperaba %s", tt.method, tt.path, tt.body, got, tt.want)
			}
		})
	}

	s.exec("UPDATE tax_classes SET is_active = false WHERE code = 'zero'")
	if got := s.answer(s.call("PATCH", s.expand("/products/{producto}"), cashier, `{"tax_class_id":"`+s.publicID("tax_classes WHERE code = 'zero'").String()+`"}`)); got != "409 tax_class_inactive" {
		t.Errorf("impuesto desactivado: %s", got)
	}
	s.exec("INSERT INTO stock_locations (branch_id, kind) SELECT id, 'sellable' FROM branches WHERE name = 'Http Centro'")
	s.exec("INSERT INTO inventory_units (location_id, product_variant_id) SELECT l.id, v.id FROM stock_locations l JOIN branches b ON b.id = l.branch_id, product_variants v WHERE b.name = 'Http Centro' AND v.sku = 'HTTP-1'")
	if got := s.answer(s.call("PATCH", s.expand("/variants/{presentación}"), cashier, `{"tracking":"quantity"}`)); got != "409 variant_in_use" {
		t.Errorf("cambiar cómo se cuenta con existencias: %s", got)
	}
}
