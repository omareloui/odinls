package views

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/application/core/product"
)

const siteName = BrandName + " " + BrandDescriptor

// defaultOGImage is the sharing image for pages without their own.
const defaultOGImage = "/images/brand/og-default.png"

// PageMeta describes a page for the document head: title, SEO and sharing
// tags.
type PageMeta struct {
	Title       string
	Description string
	// Path is the page's canonical path (e.g. "/products/wallet"). When set,
	// the canonical link and OpenGraph tags are rendered.
	Path string
	// Image is the sharing image URL (absolute or site-relative); the brand
	// image when empty.
	Image   string
	NoIndex bool
	// Type is the OpenGraph type, "website" when empty.
	Type string
}

func (m PageMeta) ogType() string {
	if m.Type == "" {
		return "website"
	}
	return m.Type
}

// ogImage is the sharing image, the brand image when the page has none.
func (m PageMeta) ogImage() string {
	if m.Image == "" {
		return defaultOGImage
	}
	return m.Image
}

func pageTitle(parts ...string) string {
	return strings.Join(append(parts, siteName), " · ")
}

func currentYear() string {
	return strconv.Itoa(time.Now().Year())
}

// formatEGP formats an amount like "1,250 EGP", keeping piastres only when
// there are any.
func formatEGP(amount float64) string {
	return formatAmount(amount) + " EGP"
}

func formatAmount(amount float64) string {
	neg := amount < 0
	amount = math.Abs(math.Round(amount*100) / 100)
	whole := int64(amount)
	frac := int64(math.Round((amount - float64(whole)) * 100))

	digits := strconv.FormatInt(whole, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	if frac > 0 {
		fmt.Fprintf(&b, ".%02d", frac)
	}
	return b.String()
}

// priceLabel is a product's price, as "From X" when its variants differ.
func priceLabel(p *product.PublicProduct) string {
	lo, hi := p.PriceRange()
	if lo != hi {
		return "From " + formatEGP(lo)
	}
	return formatEGP(lo)
}

// categoryDescription is a category's meta description, e.g. "Leather
// wallets saddle stitched by hand at the Phryx atelier."
func categoryDescription(c product.CategoryEnum) string {
	return "Leather " + strings.ToLower(c.View()) + " saddle stitched by hand at the " + BrandName + " atelier."
}

// heroPiece is the landing hero's piece: the first featured product with a
// photo.
func heroPiece(featured []product.PublicProduct) (*product.PublicProduct, product.Image, bool) {
	for i := range featured {
		if img, ok := featured[i].CoverImage(); ok {
			return &featured[i], img, true
		}
	}
	return nil, product.Image{}, false
}

// srcset lists an image's stored renditions for the srcset attribute.
func srcset(img product.Image) string {
	parts := make([]string, 0, len(product.ImageSizes))
	for _, size := range product.ImageSizes {
		if u, ok := img.Sizes[size.Name]; ok {
			parts = append(parts, fmt.Sprintf("%s %dw", u, size.Width))
		}
	}
	return strings.Join(parts, ", ")
}

func imgAlt(img product.Image, fallback string) string {
	if img.Alt != "" {
		return img.Alt
	}
	return fallback
}

// availabilityLabel describes when a variant ships.
func availabilityLabel(v *product.PublicVariant) string {
	switch {
	case !v.Available:
		return "Sold out"
	case v.InStock:
		return "In stock · ready to ship"
	case v.LeadTimeDays > 0:
		return fmt.Sprintf("Made to order · ships in ~%s", pluralize(v.LeadTimeDays, "day"))
	default:
		return "Made to order"
	}
}

func pluralize(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func formatPercent(p float64) string {
	return strconv.FormatFloat(p, 'f', -1, 64) + "%"
}

// ShopQuery is the catalog's state, as carried in its URL.
type ShopQuery struct {
	Category product.CategoryEnum
	Query    string
	Page     int
}

// URL is the catalog URL for q.
func (q ShopQuery) URL() string {
	v := url.Values{}
	if q.Category != "" {
		v.Set("category", string(q.Category))
	}
	if q.Query != "" {
		v.Set("q", q.Query)
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	if len(v) == 0 {
		return "/products"
	}
	return "/products?" + v.Encode()
}

// CanonicalURL is URL without the search query, which isn't worth indexing.
func (q ShopQuery) CanonicalURL() string {
	q.Query = ""
	return q.URL()
}

func (q ShopQuery) withCategory(c product.CategoryEnum) ShopQuery {
	q.Category, q.Page = c, 0
	return q
}

func (q ShopQuery) withPage(p int) ShopQuery {
	q.Page = p
	return q
}

// ProductPath is a product's public path.
func ProductPath(slug string) string {
	return "/products/" + url.PathEscape(slug)
}

func productURL(slug string) templ.SafeURL {
	return templ.SafeURL(ProductPath(slug))
}

func variantURL(slug, variantID string) string {
	return ProductPath(slug) + "?variant=" + url.QueryEscape(variantID)
}

// whatsAppOrderURL is a wa.me link with a message about the variant.
func whatsAppOrderURL(base, productName, variantName, pageURL string) templ.SafeURL {
	msg := fmt.Sprintf("Hello, I'd like to order the %s (%s): %s", productName, variantName, pageURL)
	return templ.SafeURL(base + "?text=" + url.QueryEscape(msg))
}

// truncate shortens s to at most n runes, on a word boundary when it can.
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, ",.;:") + "…"
}
