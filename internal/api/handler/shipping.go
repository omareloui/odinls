package handler

import (
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/web/views"
)

func (h *handler) GetShippingZones(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	zones, err := h.app.ShippingService.GetZones(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	canEdit := claims.Role.IsAdmin()
	return responder.OK(responder.WithComponent(views.ShippingPage(claims, zones, canEdit, h.app.ShippingService.PickupAvailable(r.Context()))))
}

func (h *handler) EditShippingZone(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}

	gov := shipping.Governorate(strings.ToUpper(r.PathValue("governorate")))
	z := &shipping.Zone{
		Governorate: gov,
		Enabled:     isChecked(r.PostForm.Get("enabled")),
	}
	fd := &views.ShippingZoneFormData{
		Fee:           r.PostForm.Get("fee"),
		EstimatedDays: r.PostForm.Get("estimated_days"),
	}

	var err error
	z.Fee, err = parseOptionalFloat(fd.Fee)
	if err == nil && strings.TrimSpace(fd.Fee) != "" && moneyJunkRegexp.ReplaceAllString(fd.Fee, "") == "" {
		err = errs.ErrInvalidFloat
	}
	if err != nil {
		fd.Error = "Enter the fee as a number"
		return responder.UnprocessableEntity(responder.WithComponent(views.ShippingZoneRow(*z, true, fd, false)))
	}
	if fd.EstimatedDays != "" {
		days, err := parseQtyLimit(fd.EstimatedDays, 60)
		if err != nil {
			fd.Error = "Days must be between 0 and 60"
			return responder.UnprocessableEntity(responder.WithComponent(views.ShippingZoneRow(*z, true, fd, false)))
		}
		z.EstimatedDays = days
	}

	saved, err := h.app.ShippingService.UpdateZone(r.Context(), claims, z)
	if err != nil {
		fd.Error = "Fee must be 0 or more and days between 0 and 60"
		return responder.Error(err, responder.WithComponentIfValidationErr(views.ShippingZoneRow(*z, true, fd, false)))
	}
	return responder.OK(responder.WithComponent(views.ShippingZoneRow(*saved, true, nil, true)))
}
