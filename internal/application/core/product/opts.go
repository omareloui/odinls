package product

type (
	RetrieveOptsFunc func(*RetrieveOpts)
	RetrieveOpts     struct {
		PopulateUsedMaterial bool
	}
)

func WithPopulatedUserMaterial(opts *RetrieveOpts) {
	opts.PopulateUsedMaterial = true
}

func ParseRetrieveOpts(funcs ...RetrieveOptsFunc) *RetrieveOpts {
	o := &RetrieveOpts{}
	for _, fun := range funcs {
		fun(o)
	}
	return o
}

// CatalogFilter narrows the published catalog.
type CatalogFilter struct {
	Category CategoryEnum
	// Query is a full-text search over name and description.
	Query        string
	FeaturedOnly bool
}

// Page is a 1-based page request.
type Page struct {
	Number int
	Size   int
}

const (
	defaultPageSize = 24
	maxPageSize     = 100
)

// Normalized clamps the page to valid bounds.
func (p Page) Normalized() Page {
	if p.Number < 1 {
		p.Number = 1
	}
	if p.Size < 1 {
		p.Size = defaultPageSize
	}
	if p.Size > maxPageSize {
		p.Size = maxPageSize
	}
	return p
}

// Skip is the number of documents before the page.
func (p Page) Skip() int {
	return (p.Number - 1) * p.Size
}
