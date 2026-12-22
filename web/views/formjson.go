package views

import "encoding/json"

// The Alpine-driven forms read `field.value` / `field.error`, but
// formmap.FormInputData marshals as `Value` / `Error`. These MarshalJSON
// methods flatten the form data into the shape the forms expect.

func (v ProductVariantFormData) MarshalJSON() ([]byte, error) {
	usage := v.MaterialUsage
	if usage == nil {
		usage = []MaterialUsageFormData{}
	}
	return json.Marshal(struct {
		ID             alpineInputData         `json:"id"`
		Suffix         alpineInputData         `json:"suffix"`
		Name           alpineInputData         `json:"name"`
		Description    alpineInputData         `json:"description"`
		Price          alpineInputData         `json:"price"`
		WholesalePrice alpineInputData         `json:"wholesale_price"`
		TimeToCraft    alpineInputData         `json:"time_to_craft"`
		MaterialUsage  []MaterialUsageFormData `json:"material_usage"`
	}{
		ID:             toAlpineInput(v.ID),
		Suffix:         toAlpineInput(v.Suffix),
		Name:           toAlpineInput(v.Name),
		Description:    toAlpineInput(v.Description),
		Price:          toAlpineInput(v.Price),
		WholesalePrice: toAlpineInput(v.WholesalePrice),
		TimeToCraft:    toAlpineInput(v.TimeToCraft),
		MaterialUsage:  usage,
	})
}

func (m MaterialUsageFormData) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]alpineInputData{
		"material_id": toAlpineInput(m.MaterialID),
		"quantity":    toAlpineInput(m.Quantity),
	})
}
