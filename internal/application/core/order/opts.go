package order

type (
	RetrieveOptsFunc func(*RetrieveOpts)
	RetrieveOpts     struct {
		PopulateCraftsmen    bool
		PopulateClient       bool
		PopulateItemProducts bool

		// Filters (GetOrders only).
		Source        SourceEnum
		DepositStatus DepositStatusEnum
	}
)

// WithSource keeps orders from source (staff also matches orders without
// a source).
func WithSource(source SourceEnum) RetrieveOptsFunc {
	return func(opts *RetrieveOpts) {
		opts.Source = source
	}
}

// WithDepositStatus keeps orders whose deposit has status.
func WithDepositStatus(status DepositStatusEnum) RetrieveOptsFunc {
	return func(opts *RetrieveOpts) {
		opts.DepositStatus = status
	}
}

func WithPopulatedCraftsman(opts *RetrieveOpts) {
	opts.PopulateCraftsmen = true
}

func WithPopulatedClient(opts *RetrieveOpts) {
	opts.PopulateClient = true
}

func WithPopulatedItemProducts(opts *RetrieveOpts) {
	opts.PopulateItemProducts = true
}

func ParseRetrieveOpts(funcs ...RetrieveOptsFunc) *RetrieveOpts {
	o := &RetrieveOpts{}
	for _, fun := range funcs {
		fun(o)
	}
	return o
}
