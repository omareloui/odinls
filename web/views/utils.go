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
