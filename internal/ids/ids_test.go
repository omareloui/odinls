package ids

import (
	"sync"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	a, b := New(), New()
	assert.Len(t, a, 26)
	assert.True(t, Valid(a))
	assert.NotEqual(t, a, b)
	assert.Less(t, a, b, "ids should sort by creation order")
}

func TestNewConcurrent(t *testing.T) {
	const n = 1000
	var (
		mu   sync.Mutex
		seen = make(map[string]struct{}, n)
		wg   sync.WaitGroup
	)
	for range n {
		wg.Go(func() {
			id := New()
			mu.Lock()
			seen[id] = struct{}{}
			mu.Unlock()
		})
	}
	wg.Wait()
	assert.Len(t, seen, n)
}

func TestValid(t *testing.T) {
	tests := map[string]bool{
		"01ARZ3NDEKTSV4RRFFQ69G5FAV":  true,
		"":                            false,
		"01ARZ3NDEKTSV4RRFFQ69G5FA":   false, // 25 chars
		"01ARZ3NDEKTSV4RRFFQ69G5FAVX": false,
		"01ARZ3NDEKTSV4RRFFQ69G5FAU":  false, // U isn't Crockford base32
		"8ZZZZZZZZZZZZZZZZZZZZZZZZZ":  false, // overflows 128 bits
		"507f1f77bcf86cd799439011":    false, // ObjectID hex
	}
	for in, want := range tests {
		assert.Equal(t, want, Valid(in), in)
	}
}

func TestValidateTag(t *testing.T) {
	v := validator.New()
	require.NoError(t, v.RegisterValidation("ulid", Validate))
	assert.NoError(t, v.Var(New(), "ulid"))
	assert.Error(t, v.Var("nope", "ulid"))
	assert.NoError(t, v.Var("", "omitempty,ulid"))
}
