package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// defaultQuoteValidity is how long a new quote is valid by default.
const defaultQuoteValidity = 14 * 24 * time.Hour

// requestActionMsg is the message for an expected request action error, or
// "" for unexpected ones.
func requestActionMsg(err error) string {
	switch {
	case errors.Is(err, customrequest.ErrClosed),
		errors.Is(err, customrequest.ErrQuoteExpired),
		errors.Is(err, customrequest.ErrEmptyMessage),
		errors.Is(err, customrequest.ErrMessageLong),
		errors.Is(err, customrequest.ErrConflict):
		return capitalize(err.Error()) + "."
	}
	return ""
}

// Customer.

func (h *handler) GetCustomRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	fd := &views.CustomRequestFormData{}
	if c := strings.ToUpper(r.URL.Query().Get("category")); c != "" {
		fd.Category.Value = c
	}
	return responder.OK(responder.WithComponent(views.CustomRequestPage(claims, fd)))
}

func (h *handler) SubmitCustomRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	maxFile := h.cfg.UploadMaxBytes
	r.Body = http.MaxBytesReader(w, r.Body, maxFile*customrequest.MaxImages+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fd := &views.CustomRequestFormData{Images: fmt.Sprintf("The images are too large (max %d MB each).", maxFile>>20)}
			return responder.UnprocessableEntity(responder.WithComponent(views.CustomRequestForm(fd)))
		}
		return responder.BadRequest()
	}
	defer r.MultipartForm.RemoveAll()

	v := r.MultipartForm.Value
	in := &customrequest.RequestInput{
		Category:    product.CategoryEnum(firstOrEmpty(v["category"])),
		Description: firstOrEmpty(v["description"]),
		Budget:      firstOrEmpty(v["budget"]),
	}
	fd := &views.CustomRequestFormData{}
	formErr := func(err error) (templ.Component, error) {
		h.fm.MapToForm(in, err, fd)
		return responder.UnprocessableEntity(responder.WithComponent(views.CustomRequestForm(fd)))
	}

	date, err := parseFormDate(firstOrEmpty(v["desired_date"]))
	if err != nil {
		h.fm.MapToForm(in, nil, fd)
		fd.DesiredDate.Error = "Pick a valid date"
		return responder.UnprocessableEntity(responder.WithComponent(views.CustomRequestForm(fd)))
	}
	in.DesiredDate = date

	var files []*multipart.FileHeader
	for _, f := range r.MultipartForm.File["images"] {
		if f.Size > 0 {
			files = append(files, f)
		}
	}
	if len(files) > customrequest.MaxImages {
		fd.Images = fmt.Sprintf("Attach at most %d images.", customrequest.MaxImages)
		return formErr(nil)
	}
	images := make([]io.Reader, 0, len(files))
	for _, fh := range files {
		if fh.Size > maxFile {
			fd.Images = fmt.Sprintf("%s is too large (max %d MB).", fh.Filename, maxFile>>20)
			return formErr(nil)
		}
		f, err := fh.Open()
		if err != nil {
			return responder.Error(err)
		}
		defer f.Close()
		images = append(images, f)
	}

	// Make sure the customer has a client to order as.
	if _, err := h.ownClient(ctx, claims); err != nil {
		return responder.Error(err)
	}

	req, err := h.app.CustomRequestService.SubmitRequest(ctx, claims, in, images)
	if err != nil {
		var verr *formmap.ValidationError
		switch {
		case errors.As(err, &verr):
			return formErr(err)
		case errors.Is(err, customrequest.ErrInvalidImage), errors.Is(err, customrequest.ErrTooManyImages):
			fd.Images = capitalize(err.Error()) + "."
			return formErr(nil)
		}
		logger.FromCtx(ctx).Error("submitting a custom request", zap.Error(err))
		return responder.Error(err)
	}
	return responder.RedirectHX(w, responder.WithPath(views.AccountRequestPath(req.Ref)+"?sent=1"))
}

func (h *handler) GetAccountRequests(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	reqs, err := h.app.CustomRequestService.GetMyRequests(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.AccountRequestsPage(claims, reqs)))
}

func (h *handler) GetAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	req, err := h.app.CustomRequestService.GetMyRequestByRef(r.Context(), claims, r.PathValue("ref"))
	if err != nil {
		return responder.Error(err)
	}
	accept, err := h.acceptForm(r.Context(), claims, req, nil)
	if err != nil {
		return responder.Error(err)
	}
	sent := r.URL.Query().Get("sent") != ""
	return responder.OK(responder.WithComponent(views.AccountRequestPage(claims, req, accept, views.RequestPanels{}, sent)))
}

// acceptForm is the accept form for req, preselecting in's choices (or
// delivery to the default address).
func (h *handler) acceptForm(ctx context.Context, claims *jwtadapter.AccessClaims, req *customrequest.CustomRequest, in *order.CheckoutInput) (*views.AcceptForm, error) {
	if !req.CanAccept() {
		return nil, nil
	}
	cli, err := h.ownClient(ctx, claims)
	if err != nil {
		return nil, err
	}
	zones, err := h.app.ShippingService.GetDeliveryZones(ctx)
	if err != nil {
		return nil, err
	}
	a := &views.AcceptForm{
		Addresses:       cli.Addresses,
		CanDeliver:      len(zones) > 0 && len(cli.Addresses) > 0,
		PickupAvailable: h.app.ShippingService.PickupAvailable(ctx),
	}
	if in != nil {
		a.ShippingMethod, a.AddressID = string(in.ShippingMethod), in.AddressID
		return a, nil
	}
	choice := &order.CheckoutInput{}
	h.defaultCheckoutChoices(cli, choice)
	a.ShippingMethod, a.AddressID = string(choice.ShippingMethod), choice.AddressID
	if !a.CanDeliver && a.PickupAvailable {
		a.ShippingMethod = string(shipping.Pickup)
	}
	return a, nil
}

func (h *handler) AcceptAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	in := checkoutInputFromValues(r.PostForm)

	_, ord, err := h.app.CustomRequestService.AcceptQuote(ctx, claims, r.PathValue("ref"), in)
	if err == nil {
		return responder.RedirectHX(w, responder.WithPath(views.AccountOrderPath(ord.Ref)+"?placed=1"))
	}

	msg := requestActionMsg(err)
	var verr *formmap.ValidationError
	switch {
	case msg != "":
	case errors.As(err, &verr), errors.Is(err, shipping.ErrInvalidMethod):
		msg = "Choose how you'd like to get your piece."
	case errors.Is(err, order.ErrAddressRequired):
		msg = "Choose a delivery address."
	case errors.Is(err, shipping.ErrNotDeliverable):
		msg = "We don't deliver to that governorate yet. Choose another address, or pick up from the atelier."
	case errors.Is(err, shipping.ErrPickupUnavailable):
		msg = "Atelier pickup isn't available right now. Please choose delivery."
	default:
		logger.FromCtx(ctx).Error("accepting a custom request quote", zap.Error(err))
		return responder.Error(err)
	}
	return h.accountRequestResponse(ctx, claims, r.PathValue("ref"), in, views.RequestPanels{Action: msg})
}

func (h *handler) WithdrawAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	ref := r.PathValue("ref")
	if _, err := h.app.CustomRequestService.WithdrawMyRequest(r.Context(), claims, ref, r.PostForm.Get("reason")); err != nil {
		msg := requestActionMsg(err)
		if msg == "" {
			return responder.Error(err)
		}
		return h.accountRequestResponse(r.Context(), claims, ref, nil, views.RequestPanels{Action: msg})
	}
	return h.accountRequestResponse(r.Context(), claims, ref, nil, views.RequestPanels{})
}

// accountRequestResponse re-renders the customer's request page.
func (h *handler) accountRequestResponse(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, in *order.CheckoutInput, panels views.RequestPanels) (templ.Component, error) {
	req, err := h.app.CustomRequestService.GetMyRequestByRef(ctx, claims, ref)
	if err != nil {
		return responder.Error(err)
	}
	accept, err := h.acceptForm(ctx, claims, req, in)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.AccountRequestPage(claims, req, accept, panels, false)))
}

func (h *handler) PostAccountRequestMessage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	ref := r.PathValue("ref")
	path := views.AccountRequestPath(ref, "messages")
	req, err := h.app.CustomRequestService.PostMyMessage(r.Context(), claims, ref, r.PostForm.Get("body"))
	if err != nil {
		msg := requestActionMsg(err)
		if msg == "" {
			return responder.Error(err)
		}
		req, gerr := h.app.CustomRequestService.GetMyRequestByRef(r.Context(), claims, ref)
		if gerr != nil {
			return responder.Error(gerr)
		}
		return responder.UnprocessableEntity(responder.WithComponent(views.RequestThread(req, path, false, msg)))
	}
	return responder.OK(responder.WithComponent(views.RequestThread(req, path, false, "")))
}

// GetAccountRequestImage serves a reference image of the customer's own
// request.
func (h *handler) GetAccountRequestImage(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r.Context())
	f, att, err := h.app.CustomRequestService.OpenMyImage(r.Context(), claims, r.PathValue("ref"), r.PathValue("imageID"))
	servePrivateImage(w, r, f, att, err)
}

// Staff.

func (h *handler) GetRequests(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	status := customrequest.StatusEnum(strings.ToUpper(r.URL.Query().Get("status")))
	if !status.IsValid() {
		status = ""
	}
	reqs, err := h.app.CustomRequestService.GetRequests(r.Context(), claims, status)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.DashRequestsPage(claims, reqs, status)))
}

func (h *handler) GetRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	req, err := h.app.CustomRequestService.GetRequestByID(r.Context(), claims, r.PathValue("id"))
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.DashRequestPage(claims, req, h.newQuoteForm(r.Context(), req), h.app.CustomRequestService.MinDepositPercent(r.Context()), views.RequestPanels{})))
}

// newQuoteForm prefills the quote form from the current quote, or with the
// minimum deposit and the default validity.
func (h *handler) newQuoteForm(ctx context.Context, req *customrequest.CustomRequest) *views.QuoteFormData {
	in := &customrequest.QuoteInput{
		DepositPercent: h.app.CustomRequestService.MinDepositPercent(ctx),
		ValidUntil:     time.Now().Add(defaultQuoteValidity),
	}
	if q := req.Quote; q != nil {
		in.Price, in.DepositPercent, in.LeadTimeDays, in.Note = q.Price, q.DepositPercent, q.LeadTimeDays, q.Note
	}
	qf := &views.QuoteFormData{}
	h.fm.MapToForm(in, nil, qf)
	return qf
}

func (h *handler) QuoteRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	f := r.PostForm
	// Re-rendered as typed.
	qf := &views.QuoteFormData{
		Price:          formmap.FormInputData{Value: f.Get("price")},
		DepositPercent: formmap.FormInputData{Value: f.Get("deposit_percent")},
		LeadTimeDays:   formmap.FormInputData{Value: f.Get("lead_time_days")},
		Note:           formmap.FormInputData{Value: f.Get("note")},
		ValidUntil:     formmap.FormInputData{Value: f.Get("valid_until")},
	}

	in := &customrequest.QuoteInput{Note: f.Get("note")}
	var err error
	if in.Price, err = parseOptionalFloat(f.Get("price")); err != nil {
		qf.Price.Error = "Enter a valid price"
	}
	if in.DepositPercent, err = parseOptionalFloat(f.Get("deposit_percent")); err != nil {
		qf.DepositPercent.Error = "Enter a valid percent"
	}
	if in.LeadTimeDays, err = parseOptionalInt(strings.TrimSpace(f.Get("lead_time_days"))); err != nil {
		qf.LeadTimeDays.Error = "Enter a number of days"
	}
	if in.ValidUntil, err = parseFormDate(f.Get("valid_until")); err != nil {
		qf.ValidUntil.Error = "Pick a valid date"
	}
	if qf.Price.Error != "" || qf.DepositPercent.Error != "" || qf.LeadTimeDays.Error != "" || qf.ValidUntil.Error != "" {
		return h.dashRequestResponse(r.Context(), claims, id, qf, views.RequestPanels{})
	}
	// The date picks a day: the quote holds until its end.
	if !in.ValidUntil.IsZero() {
		in.ValidUntil = in.ValidUntil.Add(24*time.Hour - time.Second)
	}

	_, err = h.app.CustomRequestService.SendQuote(r.Context(), claims, id, in)
	var verr *formmap.ValidationError
	switch {
	case err == nil:
		return h.dashRequestResponse(r.Context(), claims, id, nil, views.RequestPanels{})
	case errors.As(err, &verr):
		mapped := &views.QuoteFormData{}
		h.fm.MapToForm(in, err, mapped)
		qf.Price.Error, qf.DepositPercent.Error = mapped.Price.Error, mapped.DepositPercent.Error
		qf.LeadTimeDays.Error, qf.Note.Error, qf.ValidUntil.Error = mapped.LeadTimeDays.Error, mapped.Note.Error, mapped.ValidUntil.Error
		return h.dashRequestResponse(r.Context(), claims, id, qf, views.RequestPanels{})
	case requestActionMsg(err) != "":
		return h.dashRequestResponse(r.Context(), claims, id, qf, views.RequestPanels{Action: requestActionMsg(err)})
	}
	return responder.Error(err)
}

func (h *handler) DeclineRequestByStaff(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	if _, err := h.app.CustomRequestService.DeclineRequest(r.Context(), claims, id, r.PostForm.Get("reason")); err != nil {
		msg := requestActionMsg(err)
		if msg == "" {
			return responder.Error(err)
		}
		return h.dashRequestResponse(r.Context(), claims, id, nil, views.RequestPanels{Action: msg})
	}
	return h.dashRequestResponse(r.Context(), claims, id, nil, views.RequestPanels{})
}

func (h *handler) PostRequestMessage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	path := views.DashPath("requests", id, "messages")
	req, err := h.app.CustomRequestService.PostStaffMessage(r.Context(), claims, id, r.PostForm.Get("body"))
	if err != nil {
		msg := requestActionMsg(err)
		if msg == "" {
			return responder.Error(err)
		}
		req, gerr := h.app.CustomRequestService.GetRequestByID(r.Context(), claims, id)
		if gerr != nil {
			return responder.Error(gerr)
		}
		return responder.UnprocessableEntity(responder.WithComponent(views.RequestThread(req, path, true, msg)))
	}
	return responder.OK(responder.WithComponent(views.RequestThread(req, path, true, "")))
}

// dashRequestResponse re-renders the staff request page's body (qf nil =
// a fresh quote form).
func (h *handler) dashRequestResponse(ctx context.Context, claims *jwtadapter.AccessClaims, id string, qf *views.QuoteFormData, panels views.RequestPanels) (templ.Component, error) {
	req, err := h.app.CustomRequestService.GetRequestByID(ctx, claims, id)
	if err != nil {
		return responder.Error(err)
	}
	if qf == nil {
		qf = h.newQuoteForm(ctx, req)
	}
	return responder.OK(responder.WithComponent(views.DashRequestDetail(claims, req, qf, h.app.CustomRequestService.MinDepositPercent(ctx), panels)))
}

// GetRequestImage serves any request's reference image to staff.
func (h *handler) GetRequestImage(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r.Context())
	f, att, err := h.app.CustomRequestService.OpenImage(r.Context(), claims, r.PathValue("id"), r.PathValue("imageID"))
	servePrivateImage(w, r, f, att, err)
}

// servePrivateImage streams a private uploaded image.
func servePrivateImage(w http.ResponseWriter, r *http.Request, f io.ReadCloser, att *customrequest.Attachment, err error) {
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		case errors.Is(err, errs.ErrDocumentNotFound), errors.Is(err, errs.ErrInvalidID):
			http.NotFound(w, r)
		default:
			logger.FromCtx(r.Context()).Error("opening a reference image", zap.Error(err))
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}
	defer f.Close()

	hd := w.Header()
	hd.Set("Content-Type", att.ContentType)
	hd.Set("Content-Disposition", "inline")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "private, max-age=3600")
	hd.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
	if _, err := io.Copy(w, f); err != nil {
		logger.FromCtx(r.Context()).Warn("serving a reference image", zap.Error(err))
	}
}
