package handler

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

func (h *handler) GetProducts(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)

	claims := getClaims(ctx)

	l.Debug("getting the products...", zap.Any("claims", claims))
	prods, err := h.app.ProductService.GetProducts(ctx, claims, product.WithPopulatedUserMaterial)
	if err != nil {
		l.Error("getting the products", zap.Error(err), zap.Any("claims", claims))
		return responder.Error(err)
	}

	materials, err := h.app.MaterialService.GetMaterials(ctx, claims)
	if err != nil {
		l.Error("getting the materials", zap.Error(err), zap.Any("claims", claims))
		return responder.Error(err)
	}

	l.Debug("rendering the products page...")
	comp := views.ProductsPage(claims, prods, materials)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) CreateProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	l := logger.FromCtx(ctx)

	prod := new(product.Product)
	err := populateProductForm(r, prod)
	if err != nil {
		l.Error("populating the product", zap.Error(err))
		return responder.BadRequest()
	}

	l.Debug("populated the product", zap.Any("product", prod))

	createdProd, err := h.app.ProductService.CreateProduct(ctx, claims, prod, product.WithPopulatedUserMaterial)
	if err != nil {
		l.Error("creating the product", zap.Any("product", prod), zap.Error(err))
		materials, matErr := h.app.MaterialService.GetMaterials(ctx, claims)
		if matErr != nil {
			return responder.Error(matErr)
		}

		fd := new(views.ProductFormData)
		h.fm.MapToForm(prod, err, fd)
		comp := views.CreateProductForm(prod, fd, materials, claims.HourlyRate())
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	materials, err := h.app.MaterialService.GetMaterials(ctx, claims)
	if err != nil {
		return responder.Error(err)
	}

	oobComp := views.ProductOOB(createdProd, claims.HourlyRate())
	comp := views.CreateProductForm(&product.Product{},
		&views.ProductFormData{Variants: []views.ProductVariantFormData{{}}},
		materials,
		claims.HourlyRate())
	return responder.OK(responder.WithOOBComponent(w, ctx, oobComp),
		responder.WithComponent(comp))
}

func (h *handler) GetProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod, err := h.app.ProductService.GetProductByID(r.Context(), claims, id, product.WithPopulatedUserMaterial)
	if err != nil {
		return responder.Error(err)
	}
	comp := views.Product(prod, claims.HourlyRate())
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetEditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod, err := h.app.ProductService.GetProductByID(r.Context(), claims, id)
	if err != nil {
		return responder.Error(err)
	}

	materials, err := h.app.MaterialService.GetMaterials(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	fd := new(views.ProductFormData)
	h.fm.MapToForm(prod, nil, fd)
	comp := views.EditProduct(prod, fd, materials, claims.HourlyRate())
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) EditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod := new(product.Product)
	err := populateProductForm(r, prod)
	if err != nil {
		return responder.BadRequest()
	}

	submitted := *prod
	submitted.ID = id
	updated, err := h.app.ProductService.UpdateProductByID(r.Context(), claims, id, prod, product.WithPopulatedUserMaterial)
	if err != nil {
		materials, matErr := h.app.MaterialService.GetMaterials(r.Context(), claims)
		if matErr != nil {
			return responder.Error(matErr)
		}

		fd := new(views.ProductFormData)
		_ = h.fm.MapToForm(&submitted, err, fd)
		comp := views.EditProduct(&submitted, fd, materials, claims.HourlyRate())
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	return responder.OK(responder.WithComponent(views.Product(updated, claims.HourlyRate())))
}

// productVariantKeyRegexp matches indexed variant form keys, e.g.
// "variant_name-0" or "variant_material_quantity-1-2".
var productVariantKeyRegexp = regexp.MustCompile(`^variant_([a-z_]+?)-(\d+)(?:-(\d+))?$`)

// populateProductForm fills prod from the product form. Variants (and their
// material usage) come as indexed fields, which former can't populate.
func populateProductForm(r *http.Request, prod *product.Product) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	f := r.PostForm

	prod.Name = f.Get("name")
	prod.Description = f.Get("description")
	prod.Category = product.CategoryEnum(strings.TrimSpace(f.Get("category")))
	prod.Slug = f.Get("slug")
	prod.Published = f.Get("published") != ""
	prod.Featured = f.Get("featured") != ""
	deposit, err := parseOptionalFloat(strings.TrimSpace(f.Get("deposit_percent")))
	if err != nil {
		return err
	}
	prod.DepositPercent = deposit

	pz, err := parsePersonalizationForm(f)
	if err != nil {
		return err
	}
	prod.Personalization = pz

	variants := map[int]*product.Variant{}
	usages := map[int]map[int]*product.MaterialUsage{}

	for key, vals := range f {
		m := productVariantKeyRegexp.FindStringSubmatch(key)
		if m == nil || len(vals) == 0 {
			continue
		}
		field, val := m[1], strings.TrimSpace(vals[0])
		idx, _ := strconv.Atoi(m[2])

		v, ok := variants[idx]
		if !ok {
			v = &product.Variant{}
			variants[idx] = v
		}

		if m[3] != "" {
			uidx, _ := strconv.Atoi(m[3])
			if usages[idx] == nil {
				usages[idx] = map[int]*product.MaterialUsage{}
			}
			u, ok := usages[idx][uidx]
			if !ok {
				u = &product.MaterialUsage{}
				usages[idx][uidx] = u
			}
			switch field {
			case "material_id":
				u.MaterialID = val
			case "material_quantity":
				q, err := parseOptionalFloat(val)
				if err != nil {
					return err
				}
				u.Quantity = q
			}
			continue
		}

		var err error
		switch field {
		case "id":
			v.ID = val
		case "name":
			v.Name = val
		case "suffix":
			v.Suffix = val
		case "description":
			v.Description = val
		case "price":
			v.Price, err = parseOptionalFloat(val)
		case "wholesale_price":
			v.WholesalePrice, err = parseOptionalFloat(val)
		case "time_to_craft":
			var mins float64
			mins, err = parseOptionalFloat(val)
			v.TimeToCraft = time.Duration(mins * float64(time.Minute))
		case "hidden":
			v.Hidden = val != ""
		case "stock_mode":
			v.StockMode = product.StockModeEnum(val)
		case "stock_qty":
			v.StockQty, err = parseOptionalInt(val)
		}
		if err != nil {
			return err
		}
	}

	prod.Variants = sortedByIndex(variants)
	idxs := make([]int, 0, len(variants))
	for idx := range variants {
		idxs = append(idxs, idx)
	}
	slices.Sort(idxs)
	for i, idx := range idxs {
		if u := usages[idx]; u != nil {
			for _, usage := range sortedByIndex(u) {
				if usage.MaterialID == "" {
					continue
				}
				prod.Variants[i].MaterialUsage = append(prod.Variants[i].MaterialUsage, usage)
			}
		}
	}

	return nil
}

// personalizationKeyRegexp matches indexed personalization field keys, e.g.
// "pz_label-0".
var personalizationKeyRegexp = regexp.MustCompile(`^pz_([a-z_]+)-(\d+)$`)

// parsePersonalizationForm reads the product form's personalization fields
// (pz_<field>-<idx>), in index order. Select options are one per line.
func parsePersonalizationForm(f url.Values) ([]product.PersonalizationField, error) {
	fields := map[int]*product.PersonalizationField{}
	for key, vals := range f {
		m := personalizationKeyRegexp.FindStringSubmatch(key)
		if m == nil || len(vals) == 0 {
			continue
		}
		idx, err := strconv.Atoi(m[2])
		if err != nil || idx > 100 {
			continue
		}
		pf, ok := fields[idx]
		if !ok {
			pf = &product.PersonalizationField{}
			fields[idx] = pf
		}
		val := strings.TrimSpace(vals[0])
		switch m[1] {
		case "key":
			pf.Key = val
		case "label":
			pf.Label = val
		case "kind":
			pf.Kind = product.PersonalizationKindEnum(val)
		case "options":
			pf.Options = strings.Split(strings.ReplaceAll(val, "\r", ""), "\n")
		case "max_len":
			pf.MaxLen, err = parseOptionalInt(val)
		case "required":
			pf.Required = isChecked(val)
		case "surcharge":
			pf.Surcharge, err = parseOptionalFloat(val)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return sortedByIndex(fields), nil
}

// parseOptionalInt parses a whole number, treating an empty value as 0.
func parseOptionalInt(val string) (int, error) {
	if val == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(val)
	if err != nil {
		return 0, errs.ErrInvalidNumber
	}
	return n, nil
}
