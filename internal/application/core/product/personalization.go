package product

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/omareloui/formmap"
)

const (
	// MaxPersonalizationFields caps the personalization fields of a product.
	MaxPersonalizationFields = 10
	// MaxPersonalizationOptions caps a select field's options.
	MaxPersonalizationOptions = 30
	// DefaultPersonalizationMaxLen is a text field's limit when it sets
	// none.
	DefaultPersonalizationMaxLen = 40
	// MaxPersonalizationMaxLen is the longest a text field can allow.
	MaxPersonalizationMaxLen = 500
	// DefaultCustomMinDepositPercent is the least deposit a personalized
	// or custom piece asks for, unless configured otherwise.
	DefaultCustomMinDepositPercent = 50
)

// ErrInvalidPersonalization is a personalization that doesn't fit the
// product's fields. Errors wrapping it are *PersonalizationError.
var ErrInvalidPersonalization = errors.New("invalid personalization")

// PersonalizationKindEnum is how a personalization field is filled in.
type PersonalizationKindEnum string

const (
	// PersonalizationText is free text (e.g. initials to emboss).
	PersonalizationText PersonalizationKindEnum = "TEXT"
	// PersonalizationSelect is one of the field's Options (e.g. a thread
	// color).
	PersonalizationSelect PersonalizationKindEnum = "SELECT"
)

func (k PersonalizationKindEnum) View() string {
	v := map[PersonalizationKindEnum]string{
		PersonalizationText:   "Text",
		PersonalizationSelect: "Choice",
	}[k]
	if v == "" {
		return string(k)
	}
	return v
}

func PersonalizationKindsEnums() []PersonalizationKindEnum {
	return []PersonalizationKindEnum{PersonalizationText, PersonalizationSelect}
}

// PersonalizationField is something a customer can personalize on a
// product, e.g. "Initials" (text, max 3) or "Thread color" (select).
type PersonalizationField struct {
	// Key identifies the field in carts and orders. It's generated from the
	// label when empty and kept across edits, so renaming a label doesn't
	// break carts.
	Key   string                  `json:"key" bson:"key" conform:"trim,lower"`
	Label string                  `json:"label" bson:"label" conform:"trim" validate:"required,max=80"`
	Kind  PersonalizationKindEnum `json:"kind" bson:"kind" conform:"trim,upper" validate:"required,oneof=TEXT SELECT"`
	// Options are a select field's choices.
	Options []string `json:"options,omitzero" bson:"options,omitempty"`
	// MaxLen caps a text field's length in characters (0 = the default).
	MaxLen   int  `json:"max_len,omitzero" bson:"max_len,omitempty" validate:"gte=0,lte=500"`
	Required bool `json:"required" bson:"required"`
	// Surcharge is added to the unit price when the field is filled in.
	Surcharge float64 `json:"surcharge,omitzero" bson:"surcharge,omitempty" validate:"gte=0"`
}

// Limit is the most characters a text field takes.
func (f *PersonalizationField) Limit() int {
	if f.MaxLen > 0 {
		return f.MaxLen
	}
	return DefaultPersonalizationMaxLen
}

// PersonalizationValue is what a customer filled in for one field, as an
// order keeps it.
type PersonalizationValue struct {
	Key   string `json:"key" bson:"key"`
	Label string `json:"label" bson:"label"`
	Value string `json:"value" bson:"value"`
	// Surcharge is the field's surcharge per unit when it was ordered.
	Surcharge float64 `json:"surcharge,omitzero" bson:"surcharge,omitempty"`
}

// PersonalizationError says which field of a personalization is wrong.
type PersonalizationError struct {
	Label  string
	Reason string
}

func (e *PersonalizationError) Error() string {
	if e.Label == "" {
		return e.Reason
	}
	return e.Label + ": " + e.Reason
}

func (e *PersonalizationError) Unwrap() error { return ErrInvalidPersonalization }

// PersonalizationKey is a short, stable digest of filled-in values (""
// when there are none), so equal personalizations can share a cart line.
func PersonalizationKey(values map[string]string) string {
	keys := slices.Sorted(maps.Keys(values))
	h := sha256.New()
	n := 0
	for _, k := range keys {
		if values[k] == "" {
			continue
		}
		n++
		fmt.Fprintf(h, "%d:%s=%d:%s;", len(k), k, len(values[k]), values[k])
	}
	if n == 0 {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// CleanPersonalization trims values and drops empty ones (nil when none
// is left).
func CleanPersonalization(values map[string]string) map[string]string {
	var out map[string]string
	for k, v := range values {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out
}

// ResolvePersonalization checks values against the product's fields and
// returns them in field order, with labels and surcharges. Empty values
// are skipped; required fields must be filled and unknown keys are
// rejected. The error wraps ErrInvalidPersonalization.
func (p *Product) ResolvePersonalization(values map[string]string) ([]PersonalizationValue, error) {
	values = CleanPersonalization(values)
	for k := range values {
		if !slices.ContainsFunc(p.Personalization, func(f PersonalizationField) bool { return f.Key == k }) {
			return nil, &PersonalizationError{Reason: "this piece can't be personalized like that anymore"}
		}
	}

	var out []PersonalizationValue
	for _, f := range p.Personalization {
		v, ok := values[f.Key]
		if !ok {
			if f.Required {
				return nil, &PersonalizationError{Label: f.Label, Reason: "required"}
			}
			continue
		}
		switch f.Kind {
		case PersonalizationSelect:
			if !slices.Contains(f.Options, v) {
				return nil, &PersonalizationError{Label: f.Label, Reason: "pick one of the options"}
			}
		default:
			if utf8.RuneCountInString(v) > f.Limit() {
				return nil, &PersonalizationError{Label: f.Label, Reason: "at most " + strconv.Itoa(f.Limit()) + " characters"}
			}
		}
		out = append(out, PersonalizationValue{Key: f.Key, Label: f.Label, Value: v, Surcharge: f.Surcharge})
	}
	return out, nil
}

// PersonalizationSurcharge is the per-unit surcharge of filled-in values.
func PersonalizationSurcharge(values []PersonalizationValue) float64 {
	var sum float64
	for _, v := range values {
		sum += v.Surcharge
	}
	return sum
}

// normalizePersonalization fills in missing keys (from the label, made
// unique), cleans select options and checks what the validator tags can't.
// verr gets errors keyed like "Personalization[0].Options".
func normalizePersonalization(fields []PersonalizationField, verr *formmap.ValidationError) []PersonalizationField {
	if len(fields) == 0 {
		return nil
	}
	if len(fields) > MaxPersonalizationFields {
		verr.Errors["Personalization"] = formmap.ValidationField{Tag: "max", Param: strconv.Itoa(MaxPersonalizationFields), Field: "Personalization"}
	}

	taken := map[string]bool{}
	for i := range fields {
		f := &fields[i]
		key := Slugify(f.Key)
		if key == "" {
			key = Slugify(f.Label)
		}
		if key == "" {
			key = "field"
		}
		if len(key) > 40 {
			key = strings.TrimRight(key[:40], "-")
		}
		base := key
		for n := 2; taken[key]; n++ {
			key = base + "-" + strconv.Itoa(n)
		}
		taken[key] = true
		f.Key = key

		var opts []string
		for _, o := range f.Options {
			if o = strings.TrimSpace(o); o != "" && !slices.Contains(opts, o) {
				opts = append(opts, o)
			}
		}
		f.Options = opts

		prefix := fmt.Sprintf("Personalization[%d].", i)
		switch f.Kind {
		case PersonalizationSelect:
			f.MaxLen = 0
			if len(opts) == 0 {
				verr.Errors[prefix+"Options"] = formmap.ValidationField{Tag: "required", Field: "Options"}
			} else if len(opts) > MaxPersonalizationOptions {
				verr.Errors[prefix+"Options"] = formmap.ValidationField{Tag: "max", Param: strconv.Itoa(MaxPersonalizationOptions), Field: "Options"}
			}
		case PersonalizationText:
			f.Options = nil
		}
	}
	return fields
}
