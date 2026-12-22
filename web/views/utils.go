package views

import (
	"encoding/json"
	"strings"

	"github.com/omareloui/formmap"
)

func join(prefix, suffix string) string {
	if suffix == "" {
		return prefix
	}
	return strings.Join([]string{prefix, suffix}, "-")
}

func toJSON(in any) string {
	json, _ := json.Marshal(in)
	return string(json)
}

// alpineInputData is formmap.FormInputData with the lowercase JSON keys the
// Alpine forms read (`x-model="field.value"`, `field.error`).
type alpineInputData struct {
	Value string `json:"value"`
	Error string `json:"error"`
}

func toAlpineInput(d formmap.FormInputData) alpineInputData {
	return alpineInputData{Value: d.Value, Error: d.Error}
}

// alpineBoolData is alpineInputData for checkboxes: Alpine's x-model needs a
// real boolean, as the string "false" is truthy.
type alpineBoolData struct {
	Value bool   `json:"value"`
	Error string `json:"error"`
}

func toAlpineBool(d formmap.FormInputData) alpineBoolData {
	return alpineBoolData{Value: isChecked(d.Value), Error: d.Error}
}

// isChecked reports whether a form value means a ticked checkbox: "on" when
// it comes from a submitted form, "true" when mapped from a model.
func isChecked(v string) bool {
	return v == "on" || v == "true"
}
