package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/products"
)

type groupBody struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	IsActive bool      `json:"is_active" doc:"Desactivado no se puede elegir. Los productos que ya lo tenían siguen igual."`
}

type groupOutput struct {
	Body groupBody
}

type categoriesOutput struct {
	Body struct {
		Categories []groupBody `json:"categories" nullable:"false"`
	}
}

type brandsOutput struct {
	Body struct {
		Brands []groupBody `json:"brands" nullable:"false"`
	}
}

type taxClassesOutput struct {
	Body struct {
		TaxClasses []groupBody `json:"tax_classes" nullable:"false"`
	}
}

type createGroupInput struct {
	Body struct {
		Name string `json:"name" doc:"Entre 1 y 60 caracteres."`
	}
}

type updateGroupInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name     *string `json:"name,omitempty" doc:"Entre 1 y 60 caracteres."`
		IsActive *bool   `json:"is_active,omitempty" doc:"Desactivado no se puede elegir. Los productos que ya lo tenían siguen igual."`
	}
}

type productBody struct {
	ID               uuid.UUID     `json:"id"`
	Name             string        `json:"name"`
	CategoryID       uuid.UUID     `json:"category_id"`
	BrandID          *uuid.UUID    `json:"brand_id,omitempty" doc:"Falta en un producto sin marca."`
	TaxClassID       uuid.UUID     `json:"tax_class_id"`
	RequiresCustomer bool          `json:"requires_customer" doc:"No se vende como consumidor final."`
	IsActive         bool          `json:"is_active"`
	Variants         []variantBody `json:"variants" nullable:"false"`
}

type variantBody struct {
	ID           uuid.UUID `json:"id"`
	SKU          string    `json:"sku" example:"T1"`
	Name         string    `json:"name" doc:"Lo que la distingue dentro del producto. Vacío si no hace falta." example:"128 GB azul"`
	Barcode      string    `json:"barcode,omitempty"`
	Condition    string    `json:"condition" enum:"new,open_box"`
	Tracking     string    `json:"tracking" enum:"unit,quantity,none"`
	WarrantyDays int32     `json:"warranty_days"`
	IsActive     bool      `json:"is_active"`
}

type productOutput struct {
	Body productBody
}

type variantOutput struct {
	Body variantBody
}

type productsInput struct {
	Search string    `query:"search" maxLength:"100" doc:"Cada palabra debe estar en el nombre, la marca, la categoría o una presentación, su SKU o su código de barras. Las tildes no importan."`
	After  uuid.UUID `query:"after" doc:"El next de la página anterior."`
}

type productsOutput struct {
	Body struct {
		Products []productBody `json:"products" nullable:"false"`
		Next     *uuid.UUID    `json:"next,omitempty" doc:"Falta en la última página."`
	}
}

type variantInput struct {
	Name         string `json:"name,omitempty" doc:"Hasta 60 caracteres. Vacío si el producto tiene una sola presentación." example:"128 GB azul"`
	Barcode      string `json:"barcode,omitempty" doc:"Entre 4 y 64 caracteres, sin espacios."`
	Condition    string `json:"condition,omitempty" enum:"new,open_box" default:"new" doc:"open_box: se cuenta por IMEI y no tiene garantía."`
	Tracking     string `json:"tracking" enum:"unit,quantity,none" doc:"unit: por IMEI. quantity: por cantidad. none: sin existencias, como una recarga."`
	WarrantyDays int32  `json:"warranty_days,omitempty" minimum:"0" maximum:"3650"`
}

type createProductInput struct {
	Body struct {
		Name             string         `json:"name" doc:"Entre 1 y 120 caracteres."`
		CategoryID       uuid.UUID      `json:"category_id"`
		BrandID          *uuid.UUID     `json:"brand_id,omitempty"`
		TaxClassID       uuid.UUID      `json:"tax_class_id"`
		RequiresCustomer bool           `json:"requires_customer,omitempty" doc:"No se vende como consumidor final."`
		Variants         []variantInput `json:"variants" nullable:"false" minItems:"1" maxItems:"50"`
	}
}

type updateProductInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name             *string    `json:"name,omitempty" doc:"Entre 1 y 120 caracteres."`
		CategoryID       *uuid.UUID `json:"category_id,omitempty"`
		BrandID          *string    `json:"brand_id,omitempty" pattern:"^([0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})?$" doc:"Vacío la quita."`
		TaxClassID       *uuid.UUID `json:"tax_class_id,omitempty"`
		RequiresCustomer *bool      `json:"requires_customer,omitempty"`
		IsActive         *bool      `json:"is_active,omitempty"`
	}
}

type createVariantInput struct {
	ID   uuid.UUID `path:"id"`
	Body variantInput
}

type updateVariantInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name         *string `json:"name,omitempty" doc:"Hasta 60 caracteres."`
		Barcode      *string `json:"barcode,omitempty" doc:"Vacío lo quita."`
		Condition    *string `json:"condition,omitempty" enum:"new,open_box"`
		Tracking     *string `json:"tracking,omitempty" enum:"unit,quantity,none" doc:"variant_in_use: no cambia si ya tiene existencias o ventas."`
		WarrantyDays *int32  `json:"warranty_days,omitempty" minimum:"0" maximum:"3650"`
		IsActive     *bool   `json:"is_active,omitempty"`
	}
}

func registerCatalog(api huma.API, svc *access.Service, productSvc *products.Service) {
	group := sessionGroup(api, svc, web, false)
	const editors = "Pide el permiso catalog.edit en alguna sucursal: el catálogo es de todas."

	huma.Register(group, huma.Operation{
		OperationID: "list-categories", Method: http.MethodGet, Path: "/categories",
		Summary: "Todas las categorías, también las desactivadas", Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*categoriesOutput, error) {
		list, err := productSvc.Categories(ctx)
		out := &categoriesOutput{}
		out.Body.Categories = newGroupBodies(list)
		return out, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "list-brands", Method: http.MethodGet, Path: "/brands",
		Summary: "Todas las marcas, también las desactivadas", Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*brandsOutput, error) {
		list, err := productSvc.Brands(ctx)
		out := &brandsOutput{}
		out.Body.Brands = newGroupBodies(list)
		return out, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "list-tax-classes", Method: http.MethodGet, Path: "/tax-classes",
		Summary: "Los tipos de impuesto", Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*taxClassesOutput, error) {
		list, err := productSvc.TaxClasses(ctx)
		out := &taxClassesOutput{}
		out.Body.TaxClasses = newGroupBodies(list)
		return out, err
	})

	// Las categorías y las marcas se editan igual.
	for _, kind := range []struct {
		operation, path, name string
		create                func(context.Context, identity.Session, string) (catalog.Group, error)
		update                func(context.Context, identity.Session, uuid.UUID, catalog.GroupChange) (catalog.Group, error)
	}{
		{"category", "/categories", "una categoría", productSvc.CreateCategory, productSvc.UpdateCategory},
		{"brand", "/brands", "una marca", productSvc.CreateBrand, productSvc.UpdateBrand},
	} {
		huma.Register(group, huma.Operation{
			OperationID: "create-" + kind.operation, Method: http.MethodPost, Path: kind.path,
			Summary: "Crear " + kind.name, Description: editors, DefaultStatus: http.StatusCreated,
			Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		}, func(ctx context.Context, in *createGroupInput) (*groupOutput, error) {
			created, err := kind.create(ctx, sessionFrom(ctx), in.Body.Name)
			return &groupOutput{newGroupBody(created)}, err
		})
		huma.Register(group, huma.Operation{
			OperationID: "update-" + kind.operation, Method: http.MethodPatch, Path: kind.path + "/{id}",
			Summary: "Renombrar, desactivar o reactivar " + kind.name, Description: editors,
			Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		}, func(ctx context.Context, in *updateGroupInput) (*groupOutput, error) {
			updated, err := kind.update(ctx, sessionFrom(ctx), in.ID, catalog.GroupChange{Name: in.Body.Name, IsActive: in.Body.IsActive})
			return &groupOutput{newGroupBody(updated)}, err
		})
	}

	huma.Register(group, huma.Operation{
		OperationID: "list-products", Method: http.MethodGet, Path: "/products",
		Summary: "Buscar productos, también los desactivados", Description: "Por nombre, de 50 en 50.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *productsInput) (*productsOutput, error) {
		var after *uuid.UUID
		if in.After != uuid.Nil {
			after = &in.After
		}
		list, more, err := productSvc.Products(ctx, in.Search, after)
		if err != nil {
			return nil, err
		}
		out := &productsOutput{}
		out.Body.Products = make([]productBody, len(list))
		for i, p := range list {
			out.Body.Products[i] = newProductBody(p)
		}
		if more {
			out.Body.Next = &list[len(list)-1].PublicID
		}
		return out, nil
	})
	huma.Register(group, huma.Operation{
		OperationID: "get-product", Method: http.MethodGet, Path: "/products/{id}",
		Summary: "Un producto con sus presentaciones", Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*productOutput, error) {
		p, err := productSvc.Product(ctx, in.ID)
		return &productOutput{newProductBody(p)}, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "create-product", Method: http.MethodPost, Path: "/products",
		Summary: "Registrar un producto con sus presentaciones", Description: "El SKU de cada una lo pone el sistema. " + editors,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *createProductInput) (*productOutput, error) {
		p := catalog.NewProduct{
			Name: in.Body.Name, CategoryID: in.Body.CategoryID, BrandID: in.Body.BrandID, TaxClassID: in.Body.TaxClassID,
			RequiresCustomer: in.Body.RequiresCustomer, Variants: make([]catalog.NewVariant, len(in.Body.Variants)),
		}
		for i, v := range in.Body.Variants {
			p.Variants[i] = catalog.NewVariant(v)
		}
		created, err := productSvc.CreateProduct(ctx, sessionFrom(ctx), p)
		return &productOutput{newProductBody(created)}, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "update-product", Method: http.MethodPatch, Path: "/products/{id}",
		Summary: "Corregir, desactivar o reactivar un producto", Description: editors,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateProductInput) (*productOutput, error) {
		c := catalog.ProductChange{
			Name: in.Body.Name, CategoryID: in.Body.CategoryID, TaxClassID: in.Body.TaxClassID,
			RequiresCustomer: in.Body.RequiresCustomer, IsActive: in.Body.IsActive,
		}
		if in.Body.BrandID != nil {
			// Su formato ya está comprobado: solo falla vacío, que la quita.
			brand, err := uuid.Parse(*in.Body.BrandID)
			c.BrandID = &uuid.NullUUID{UUID: brand, Valid: err == nil}
		}
		updated, err := productSvc.UpdateProduct(ctx, sessionFrom(ctx), in.ID, c)
		return &productOutput{newProductBody(updated)}, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "create-variant", Method: http.MethodPost, Path: "/products/{id}/variants",
		Summary: "Agregar una presentación a un producto", Description: "Su SKU lo pone el sistema. " + editors,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *createVariantInput) (*variantOutput, error) {
		created, err := productSvc.CreateVariant(ctx, sessionFrom(ctx), in.ID, catalog.NewVariant(in.Body))
		return &variantOutput{newVariantBody(created)}, err
	})
	huma.Register(group, huma.Operation{
		OperationID: "update-variant", Method: http.MethodPatch, Path: "/variants/{id}",
		Summary: "Corregir, desactivar o reactivar una presentación", Description: editors,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateVariantInput) (*variantOutput, error) {
		updated, err := productSvc.UpdateVariant(ctx, sessionFrom(ctx), in.ID, catalog.VariantChange(in.Body))
		return &variantOutput{newVariantBody(updated)}, err
	})
}

func newGroupBody(g catalog.Group) groupBody {
	return groupBody{ID: g.PublicID, Name: g.Name, IsActive: g.IsActive}
}

func newGroupBodies(groups []catalog.Group) []groupBody {
	bodies := make([]groupBody, len(groups))
	for i, g := range groups {
		bodies[i] = newGroupBody(g)
	}
	return bodies
}

func newProductBody(p catalog.Product) productBody {
	body := productBody{
		ID: p.PublicID, Name: p.Name, CategoryID: p.CategoryID, BrandID: p.BrandID, TaxClassID: p.TaxClassID,
		RequiresCustomer: p.RequiresCustomer, IsActive: p.IsActive, Variants: make([]variantBody, len(p.Variants)),
	}
	for i, v := range p.Variants {
		body.Variants[i] = newVariantBody(v)
	}
	return body
}

func newVariantBody(v catalog.Variant) variantBody {
	return variantBody{
		ID: v.PublicID, SKU: v.SKU, Name: v.Name, Barcode: v.Barcode, Condition: v.Condition, Tracking: v.Tracking,
		WarrantyDays: v.WarrantyDays, IsActive: v.IsActive,
	}
}
