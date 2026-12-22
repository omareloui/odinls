package settings

import "context"

type ctxKey struct{}

// WithContext returns ctx carrying s, so views can read the store settings
// without every handler passing them down.
func WithContext(ctx context.Context, s StoreSettings) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// FromContext returns the store settings carried by ctx, or empty settings.
func FromContext(ctx context.Context) StoreSettings {
	s, _ := ctx.Value(ctxKey{}).(StoreSettings)
	return s
}
