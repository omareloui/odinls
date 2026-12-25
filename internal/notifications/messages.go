package notifications

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"github.com/omareloui/odinls/web/views/emails"
	"go.uber.org/zap"
)

// draft is an email before rendering.
type draft struct {
	to    []string
	email emails.Email
}

// env is what the emails of one event share: the store and its links.
type env struct {
	settings *settings.StoreSettings
	store    emails.Store
}

func (e env) link(path string) string {
	return e.store.BaseURL + path
}

func (d *Dispatcher) env(ctx context.Context) env {
	s, err := d.settings.GetStoreSettings(ctx, nil)
	if err != nil || s == nil {
		logger.FromCtx(ctx).Warn("emails without the store settings", zap.Error(err))
		s = &settings.StoreSettings{}
	}
	base := strings.TrimRight(s.SiteURL, "/")
	if base == "" {
		base = strings.TrimRight(d.cfg.BaseURL, "/")
	}
	return env{
		settings: s,
		store: emails.Store{
			Name:       views.BrandName,
			Descriptor: views.BrandDescriptor,
			Domain:     views.BrandDomain,
			Handle:     views.BrandHandle,
			BaseURL:    base,
			Email:      s.Email,
			WhatsApp:   s.WhatsApp,
			Address:    s.Address,
		},
	}
}

// messagesFor renders the emails event e calls for (none for events nobody
// is told about).
func (d *Dispatcher) messagesFor(ctx context.Context, e events.Event) ([]interfaces.Message, error) {
	en := d.env(ctx)

	var drafts []draft
	switch ev := e.(type) {
	case order.Placed:
		drafts = append(drafts, d.toCustomer(ev.Order, placedEmail(en, ev.Order))...)
		drafts = append(drafts, d.toAdmins(newOrderEmail(en, ev.Order))...)
	case order.ProofUploaded:
		drafts = append(drafts, d.toAdmins(proofEmail(en, ev.Order))...)
	case order.DepositReceived:
		drafts = append(drafts, d.toCustomer(ev.Order, depositReceivedEmail(en, ev.Order))...)
	case order.PaidOnline:
		drafts = append(drafts, d.toCustomer(ev.Order, paidOnlineEmail(en, ev))...)
		drafts = append(drafts, d.toAdmins(paidOnlineAdminEmail(en, ev))...)
	case order.DepositRejected:
		drafts = append(drafts, d.toCustomer(ev.Order, depositRejectedEmail(en, ev.Order))...)
	case order.StatusChanged:
		if em, ok := statusEmail(en, ev.Order); ok {
			drafts = append(drafts, d.toCustomer(ev.Order, em)...)
		}
	case order.Canceled:
		drafts = append(drafts, d.toCustomer(ev.Order, canceledEmail(en, ev.Order))...)
		// Staff know about their own cancels.
		if ev.Order.CanceledBy == order.CanceledByCustomer {
			drafts = append(drafts, d.toAdmins(canceledAdminEmail(en, ev.Order))...)
		}
	case order.RefundRecorded:
		drafts = append(drafts, d.toCustomer(ev.Order, refundEmail(en, ev.Order, ev.Refund))...)
	case user.VerificationRequested:
		drafts = append(drafts, draft{to: []string{ev.Email}, email: verifyEmail(en, ev)})
	case user.PasswordResetRequested:
		drafts = append(drafts, draft{to: []string{ev.Email}, email: resetEmail(en, ev)})
	default:
		drafts = append(drafts, d.requestDrafts(en, e)...)
	}

	msgs := make([]interfaces.Message, 0, len(drafts))
	for _, dr := range drafts {
		html, text, err := dr.email.Render(ctx)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, interfaces.Message{To: dr.to, Subject: dr.email.Subject, HTML: html, Text: text})
	}
	return msgs, nil
}

// toCustomer addresses em to the order's customer, if the order has their
// email (staff orders usually don't).
func (d *Dispatcher) toCustomer(ord *order.Order, em emails.Email) []draft {
	if ord.CustomerEmail == "" {
		return nil
	}
	return []draft{{to: []string{ord.CustomerEmail}, email: em}}
}

func (d *Dispatcher) toAdmins(em emails.Email) []draft {
	if len(d.cfg.AdminEmails) == 0 {
		return nil
	}
	return []draft{{to: d.cfg.AdminEmails, email: em}}
}

// Building blocks.

func greeting(name string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(name), " ")
	if first == "" {
		return "Hello,"
	}
	return "Hi " + first + ","
}

func ref(ord *order.Order) string {
	if v := ord.RefView(); v != "" {
		return v
	}
	return ord.Ref
}

func summary(ord *order.Order) *emails.OrderSummary {
	s := &emails.OrderSummary{
		Ref:        ref(ord),
		Subtotal:   ord.Subtotal(),
		Shipping:   ord.ShippingFee(),
		Total:      ord.TotalPrice(),
		Deposit:    ord.Deposit.Amount,
		BalanceDue: ord.BalanceDue(),
	}
	switch ord.ShippingMethod {
	case shipping.Pickup:
		s.ShippingLabel = "atelier pickup"
	case shipping.Delivery:
		if a := ord.ShippingAddress; a != nil {
			s.ShippingLabel = a.Governorate.View()
		}
	}
	for _, it := range ord.Items {
		s.Lines = append(s.Lines, emails.Line{
			Name:   it.Snapshot.ProductName,
			Detail: itemDetail(it.Snapshot),
			Qty:    int(it.Quantity),
			Total:  it.TotalPrice(),
		})
	}
	return s
}

// itemDetail is an email line's detail: the variant and what was
// personalized.
func itemDetail(s order.ItemSnapshot) string {
	parts := []string{}
	if s.VariantName != "" {
		parts = append(parts, s.VariantName)
	}
	for _, v := range s.Personalization {
		parts = append(parts, v.Label+": “"+v.Value+"”")
	}
	return strings.Join(parts, " · ")
}

func orderAction(en env, ord *order.Order, label string) *emails.Action {
	return &emails.Action{Label: label, URL: en.link(views.AccountOrderPath(ord.Ref))}
}

func dashAction(en env, ord *order.Order) *emails.Action {
	return &emails.Action{Label: "Open in the dashboard", URL: en.link(views.DashPath("orders", ord.ID))}
}

// transferDetails are the store's manual transfer methods.
func transferDetails(s *settings.StoreSettings) []emails.Detail {
	var ds []emails.Detail
	if s.InstaPay != "" {
		ds = append(ds, emails.Detail{Label: "InstaPay", Value: s.InstaPay})
	}
	if s.VodafoneCash != "" {
		ds = append(ds, emails.Detail{Label: "Vodafone Cash", Value: s.VodafoneCash})
	}
	return ds
}

func addressLine(a *client.Address) string {
	parts := []string{}
	for _, p := range []string{a.Street, a.Building, a.City, a.Governorate.View()} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// Customer emails.

func placedEmail(en env, ord *order.Order) emails.Email {
	em := emails.Email{
		Store:     en.store,
		Subject:   fmt.Sprintf("We received your order %s", ref(ord)),
		Preheader: fmt.Sprintf("Order %s · %s", ref(ord), emails.EGP(ord.TotalPrice())),
		Greeting:  greeting(ord.CustomerName),
		Heading:   "Thank you for your order",
		Paragraphs: []string{
			fmt.Sprintf("We've received order %s and will confirm it shortly.", ref(ord)),
		},
		Order:    summary(ord),
		Action:   orderAction(en, ord, "View your order"),
		Footnote: "You can cancel the order from its page until we start crafting it.",
	}
	if ord.Deposit.Required() && ord.Deposit.AcceptsProofs() {
		em.Paragraphs = append(em.Paragraphs,
			fmt.Sprintf("Your order needs a %s deposit before we start crafting. Transfer it with one of the methods below, then upload a screenshot of the transfer on your order page. The rest is paid on delivery.", emails.EGP(ord.Deposit.Amount)))
		em.Details = transferDetails(en.settings)
		em.Action = orderAction(en, ord, "Upload your transfer proof")
	} else {
		em.Paragraphs = append(em.Paragraphs, "You'll pay in cash on delivery.")
	}
	switch {
	case ord.ShippingMethod == shipping.Pickup && en.settings.Address != "":
		em.Paragraphs = append(em.Paragraphs, "You'll pick it up from the atelier: "+en.settings.Address+". We'll email you when it's ready.")
	case ord.ShippingAddress != nil:
		em.Paragraphs = append(em.Paragraphs, "We'll deliver it to "+addressLine(ord.ShippingAddress)+".")
	}
	return em
}

func depositReceivedEmail(en env, ord *order.Order) emails.Email {
	p := fmt.Sprintf("We received your %s deposit for order %s.", emails.EGP(ord.Deposit.Amount), ref(ord))
	if ord.Status == order.StatusConfirmed {
		p += " Your order is confirmed, and we'll let you know when crafting starts."
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Deposit received for order %s", ref(ord)),
		Preheader:  p,
		Greeting:   greeting(ord.CustomerName),
		Heading:    "Your deposit is in",
		Paragraphs: []string{p},
		Order:      summary(ord),
		Action:     orderAction(en, ord, "View your order"),
	}
}

func paidOnlineEmail(en env, ev order.PaidOnline) emails.Email {
	ord := ev.Order
	what := "deposit"
	if ev.Purpose == order.PurposeFull {
		what = "payment"
	}
	p := fmt.Sprintf("We received your %s %s for order %s.", emails.EGP(ev.Amount), what, ref(ord))
	if ord.Status == order.StatusConfirmed {
		p += " Your order is confirmed, and we'll let you know when crafting starts."
	}
	paras := []string{p}
	if ev.Purpose == order.PurposeFull {
		paras = append(paras, "Your order is paid in full: there's nothing to pay on delivery.")
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Payment received for order %s", ref(ord)),
		Preheader:  p,
		Greeting:   greeting(ord.CustomerName),
		Heading:    "Your payment is in",
		Paragraphs: paras,
		Order:      summary(ord),
		Action:     orderAction(en, ord, "View your order"),
	}
}

func depositRejectedEmail(en env, ord *order.Order) emails.Email {
	em := emails.Email{
		Store:    en.store,
		Subject:  fmt.Sprintf("We couldn't confirm your deposit for order %s", ref(ord)),
		Greeting: greeting(ord.CustomerName),
		Heading:  "We couldn't confirm your deposit",
		Paragraphs: []string{
			fmt.Sprintf("We couldn't match your transfer proof for order %s to a %s payment.", ref(ord), emails.EGP(ord.Deposit.Amount)),
			"Please check the transfer and upload a new proof on your order page. If you think this is a mistake, reply to this email.",
		},
		Action: orderAction(en, ord, "Upload a new proof"),
	}
	if note := ord.Deposit.RejectionNote; note != "" {
		em.Details = append(em.Details, emails.Detail{Label: "Reason", Value: note})
	}
	em.Details = append(em.Details, transferDetails(en.settings)...)
	return em
}

// statusEmail is the email for the order's new status, for the statuses
// customers hear about.
func statusEmail(en env, ord *order.Order) (emails.Email, bool) {
	em := emails.Email{
		Store:    en.store,
		Greeting: greeting(ord.CustomerName),
		Action:   orderAction(en, ord, "Track your order"),
	}
	r := ref(ord)
	switch ord.Status {
	case order.StatusConfirmed:
		em.Subject = fmt.Sprintf("Order %s is confirmed", r)
		em.Heading = "Your order is confirmed"
		em.Paragraphs = []string{"We've confirmed your order and scheduled it for crafting. We'll let you know when we start."}
	case order.StatusInProgress:
		em.Subject = fmt.Sprintf("Order %s is being crafted", r)
		em.Heading = "We've started crafting"
		em.Paragraphs = []string{"We've started on your order. Each piece is cut and stitched by hand, so it takes time. We'll email you when it leaves the atelier."}
	case order.StatusShipping:
		due := ord.RemainingAmount()
		if ord.ShippingMethod == shipping.Pickup {
			em.Subject = fmt.Sprintf("Order %s is ready for pickup", r)
			em.Heading = "Your order is ready"
			p := "Your order is ready for pickup from the atelier."
			if a := en.settings.Address; a != "" {
				p = "Your order is ready for pickup from the atelier: " + a + "."
			}
			em.Paragraphs = []string{p}
			if due > 0 {
				em.Paragraphs = append(em.Paragraphs, "Please have "+emails.EGP(due)+" ready when you pick it up.")
			}
		} else {
			em.Subject = fmt.Sprintf("Order %s is on its way", r)
			em.Heading = "Your order is on its way"
			p := "Your order has left the atelier."
			if ord.ShippingDays > 0 {
				p += fmt.Sprintf(" It should reach you within %d days.", ord.ShippingDays)
			}
			em.Paragraphs = []string{p}
			if due > 0 {
				em.Paragraphs = append(em.Paragraphs, "Please have "+emails.EGP(due)+" ready in cash for the courier.")
			}
		}
	case order.StatusCompleted:
		em.Subject = fmt.Sprintf("Order %s is complete", r)
		em.Heading = "Thank you"
		em.Paragraphs = []string{"Your order is complete. Use it every day: the leather softens and darkens with wear, and only gets better."}
		em.Action = &emails.Action{Label: "Back to the shop", URL: en.link("/products")}
	default:
		return emails.Email{}, false
	}
	em.Preheader = em.Paragraphs[0]
	return em, true
}

// depositOutcome explains what the cancel did to the deposit.
func depositOutcome(ord *order.Order) string {
	amount := emails.EGP(ord.Deposit.Amount)
	if due := ord.OnlineRefundDue(); due > 0 {
		out := fmt.Sprintf("We're refunding %s to the card or wallet you paid with, and will email you once it's sent.", emails.EGP(due))
		if ord.Deposit.Status == order.DepositForfeited {
			out = fmt.Sprintf("Materials for your order had already been committed, so the %s deposit isn't refundable. ", amount) + out
		}
		return out
	}
	switch ord.Deposit.Status {
	case order.DepositRefundPending:
		return fmt.Sprintf("We'll refund your %s deposit and email you once it's sent.", amount)
	case order.DepositForfeited:
		return fmt.Sprintf("Materials for your order had already been committed, so the %s deposit isn't refundable.", amount)
	}
	return ""
}

// cancelReason is the note left with the cancel, if any.
func cancelReason(ord *order.Order) string {
	for i := len(ord.StatusHistory) - 1; i >= 0; i-- {
		if c := ord.StatusHistory[i]; c.Status == order.StatusCanceled {
			return c.Note
		}
	}
	return ""
}

func canceledEmail(en env, ord *order.Order) emails.Email {
	r := ref(ord)
	em := emails.Email{
		Store:    en.store,
		Subject:  fmt.Sprintf("Order %s was canceled", r),
		Greeting: greeting(ord.CustomerName),
		Heading:  "Your order was canceled",
		Action:   orderAction(en, ord, "View your order"),
	}
	if ord.CanceledBy == order.CanceledByCustomer {
		em.Paragraphs = []string{fmt.Sprintf("As you asked, we've canceled order %s.", r)}
	} else {
		em.Paragraphs = []string{fmt.Sprintf("We're sorry, we had to cancel order %s.", r)}
		if reason := cancelReason(ord); reason != "" {
			em.Details = []emails.Detail{{Label: "Reason", Value: reason}}
		}
	}
	if o := depositOutcome(ord); o != "" {
		em.Paragraphs = append(em.Paragraphs, o)
	}
	em.Footnote = "Questions? Reply to this email and we'll help."
	em.Preheader = em.Paragraphs[0]
	return em
}

func refundEmail(en env, ord *order.Order, rf order.Refund) emails.Email {
	date := rf.Date
	if date.IsZero() {
		date = time.Now()
	}
	p := fmt.Sprintf("We've sent back your %s deposit for order %s.", emails.EGP(rf.Amount), ref(ord))
	if rf.Method == order.RefundOnline {
		p = fmt.Sprintf("We've refunded %s for order %s to the card or wallet you paid with.", emails.EGP(rf.Amount), ref(ord))
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Your refund for order %s was sent", ref(ord)),
		Preheader:  p,
		Greeting:   greeting(ord.CustomerName),
		Heading:    "Your refund is on its way",
		Paragraphs: []string{p, "Depending on the method, it may take a day or two to show up."},
		Details: []emails.Detail{
			{Label: "Amount", Value: emails.EGP(rf.Amount)},
			{Label: "Method", Value: rf.Method.View()},
			{Label: "Date", Value: date.Format("2 January 2006")},
		},
		Action: orderAction(en, ord, "View your order"),
	}
}

// Staff emails.

func customerDetails(ord *order.Order) []emails.Detail {
	var ds []emails.Detail
	for _, d := range []emails.Detail{
		{Label: "Customer", Value: ord.CustomerName},
		{Label: "Email", Value: ord.CustomerEmail},
		{Label: "Phone", Value: ord.CustomerPhone},
	} {
		if d.Value != "" {
			ds = append(ds, d)
		}
	}
	return ds
}

func newOrderEmail(en env, ord *order.Order) emails.Email {
	ds := customerDetails(ord)
	if ord.ShippingAddress != nil {
		ds = append(ds, emails.Detail{Label: "Deliver to", Value: addressLine(ord.ShippingAddress)})
	} else if ord.ShippingMethod == shipping.Pickup {
		ds = append(ds, emails.Detail{Label: "Shipping", Value: "Atelier pickup"})
	}
	if ord.Note != "" {
		ds = append(ds, emails.Detail{Label: "Note", Value: ord.Note})
	}
	p := fmt.Sprintf("%s placed order %s for %s.", orDefault(ord.CustomerName, "A customer"), ref(ord), emails.EGP(ord.TotalPrice()))
	if ord.Deposit.Required() {
		p += fmt.Sprintf(" It needs a %s deposit.", emails.EGP(ord.Deposit.Amount))
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("New order %s · %s", ref(ord), emails.EGP(ord.TotalPrice())),
		Preheader:  p,
		Heading:    "New order",
		Paragraphs: []string{p},
		Details:    ds,
		Order:      summary(ord),
		Action:     dashAction(en, ord),
	}
}

func proofEmail(en env, ord *order.Order) emails.Email {
	p := fmt.Sprintf("%s uploaded a transfer proof for the %s deposit of order %s. Check it against your InstaPay or Vodafone Cash history, then confirm or reject it.",
		orDefault(ord.CustomerName, "The customer"), emails.EGP(ord.Deposit.Amount), ref(ord))
	ds := customerDetails(ord)
	if n := len(ord.PaymentProofs); n > 0 && ord.PaymentProofs[n-1].Note != "" {
		ds = append(ds, emails.Detail{Label: "Their note", Value: ord.PaymentProofs[n-1].Note})
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Deposit proof for order %s", ref(ord)),
		Preheader:  p,
		Heading:    "A deposit proof to check",
		Paragraphs: []string{p},
		Details:    ds,
		Action:     dashAction(en, ord),
	}
}

func paidOnlineAdminEmail(en env, ev order.PaidOnline) emails.Email {
	ord := ev.Order
	provider := ""
	if ps := ord.OnlinePayments(); len(ps) > 0 {
		provider = ps[len(ps)-1].Provider
	}
	p := fmt.Sprintf("%s paid %s online (%s) for order %s.",
		orDefault(ord.CustomerName, "The customer"), emails.EGP(ev.Amount), strings.ToLower(ev.Purpose.View()), ref(ord))
	ds := append(customerDetails(ord), emails.Detail{Label: "Provider", Value: provider})
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Online payment for order %s", ref(ord)),
		Preheader:  p,
		Heading:    "An online payment came in",
		Paragraphs: []string{p},
		Details:    ds,
		Action:     dashAction(en, ord),
	}
}

func canceledAdminEmail(en env, ord *order.Order) emails.Email {
	p := fmt.Sprintf("%s canceled order %s.", orDefault(ord.CustomerName, "The customer"), ref(ord))
	ds := customerDetails(ord)
	if reason := cancelReason(ord); reason != "" {
		ds = append(ds, emails.Detail{Label: "Reason", Value: reason})
	}
	if ord.Deposit.Required() {
		ds = append(ds, emails.Detail{Label: "Deposit", Value: ord.Deposit.Status.View() + " (" + emails.EGP(ord.Deposit.Amount) + ")"})
	}
	paras := []string{p}
	if due := ord.OnlineRefundDue(); due > 0 {
		paras = append(paras, fmt.Sprintf("%s paid online is being refunded through the provider; check the order if it doesn't go through.", emails.EGP(due)))
	} else if ord.Deposit.Status == order.DepositRefundPending {
		paras = append(paras, "The deposit is waiting to be refunded: record the refund on the order once it's sent.")
	}
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Order %s was canceled by the customer", ref(ord)),
		Preheader:  p,
		Heading:    "Order canceled",
		Paragraphs: paras,
		Details:    ds,
		Action:     dashAction(en, ord),
	}
}

// Account emails.

func verifyEmail(en env, ev user.VerificationRequested) emails.Email {
	return emails.Email{
		Store:      en.store,
		Subject:    "Confirm your email",
		Preheader:  "Confirm your email to finish setting up your account.",
		Greeting:   greeting(ev.Name.FullName()),
		Heading:    "Confirm your email",
		Paragraphs: []string{fmt.Sprintf("Please confirm %s is your email to finish setting up your %s account.", ev.Email, en.store.Name)},
		Action:     &emails.Action{Label: "Confirm email", URL: en.link(views.VerifyEmailPath + "?token=" + url.QueryEscape(ev.Token))},
		Footnote:   fmt.Sprintf("The link works for %d hours. If you didn't create an account, you can ignore this email.", int(user.VerifyEmailTTL.Hours())),
	}
}

func resetEmail(en env, ev user.PasswordResetRequested) emails.Email {
	return emails.Email{
		Store:      en.store,
		Subject:    "Reset your password",
		Preheader:  "A link to choose a new password.",
		Greeting:   greeting(ev.Name.FullName()),
		Heading:    "Reset your password",
		Paragraphs: []string{fmt.Sprintf("We received a request to reset the password of your %s account. Choose a new one with the button below.", en.store.Name)},
		Action:     &emails.Action{Label: "Choose a new password", URL: en.link(views.ResetPasswordPath + "?token=" + url.QueryEscape(ev.Token))},
		Footnote:   "The link works once, for an hour. If you didn't ask for it, ignore this email: your password won't change.",
	}
}

func orDefault(s, dflt string) string {
	if strings.TrimSpace(s) == "" {
		return dflt
	}
	return s
}
