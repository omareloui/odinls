package notifications

import (
	"fmt"
	"strconv"

	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/web/views"
	"github.com/omareloui/odinls/web/views/emails"
)

// Custom request emails.

// requestDrafts are the emails for a custom request event.
func (d *Dispatcher) requestDrafts(en env, e any) []draft {
	var drafts []draft
	switch ev := e.(type) {
	case customrequest.Submitted:
		drafts = append(drafts, d.toRequester(ev.Request, requestReceivedEmail(en, ev.Request))...)
		drafts = append(drafts, d.toAdmins(newRequestEmail(en, ev.Request))...)
	case customrequest.Quoted:
		drafts = append(drafts, d.toRequester(ev.Request, quoteEmail(en, ev.Request))...)
	case customrequest.MessagePosted:
		if ev.Message.FromStaff {
			drafts = append(drafts, d.toRequester(ev.Request, staffMessageEmail(en, ev.Request, ev.Message))...)
		} else {
			drafts = append(drafts, d.toAdmins(customerMessageEmail(en, ev.Request, ev.Message))...)
		}
	case customrequest.Closed:
		if ev.Request.ClosedBy == customrequest.ClosedByStaff {
			drafts = append(drafts, d.toRequester(ev.Request, requestDeclinedEmail(en, ev.Request))...)
		} else {
			drafts = append(drafts, d.toAdmins(requestWithdrawnEmail(en, ev.Request))...)
		}
	}
	// Accepted needs no email of its own: the order it placed sends
	// order.Placed.
	return drafts
}

func (d *Dispatcher) toRequester(r *customrequest.CustomRequest, em emails.Email) []draft {
	if r.CustomerEmail == "" {
		return nil
	}
	return []draft{{to: []string{r.CustomerEmail}, email: em}}
}

func requestAction(en env, r *customrequest.CustomRequest, label string) *emails.Action {
	return &emails.Action{Label: label, URL: en.link(views.AccountRequestPath(r.Ref))}
}

func requestDashAction(en env, r *customrequest.CustomRequest) *emails.Action {
	return &emails.Action{Label: "Open in the dashboard", URL: en.link(views.DashPath("requests", r.ID))}
}

func requestDetails(r *customrequest.CustomRequest) []emails.Detail {
	ds := []emails.Detail{{Label: "Piece", Value: r.Category.View()}}
	if r.Budget != "" {
		ds = append(ds, emails.Detail{Label: "Budget", Value: r.Budget})
	}
	if !r.DesiredDate.IsZero() {
		ds = append(ds, emails.Detail{Label: "Wanted by", Value: r.DesiredDate.Format("2 Jan 2006")})
	}
	if n := len(r.ReferenceImages); n > 0 {
		ds = append(ds, emails.Detail{Label: "Reference images", Value: strconv.Itoa(n)})
	}
	return ds
}

func excerpt(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func requestReceivedEmail(en env, r *customrequest.CustomRequest) emails.Email {
	return emails.Email{
		Store:     en.store,
		Subject:   fmt.Sprintf("We received your custom request %s", r.RefView()),
		Preheader: "We'll look at it and send you a quote.",
		Greeting:  greeting(r.CustomerName),
		Heading:   "Thank you for your request",
		Paragraphs: []string{
			"We've received your request for a custom piece. We'll look at it and send you a quote, usually within a few days.",
			"If we need anything else, we'll write to you on the request's page.",
		},
		Details: requestDetails(r),
		Action:  requestAction(en, r, "View your request"),
	}
}

func quoteEmail(en env, r *customrequest.CustomRequest) emails.Email {
	q := r.Quote
	em := emails.Email{
		Store:     en.store,
		Subject:   fmt.Sprintf("Your quote for request %s", r.RefView()),
		Preheader: fmt.Sprintf("%s, ready in about %d days", emails.EGP(q.Price), q.LeadTimeDays),
		Greeting:  greeting(r.CustomerName),
		Heading:   "Your quote is ready",
		Paragraphs: []string{
			fmt.Sprintf("Here's our quote for your %s. Accept it on the request's page to place the order; we start crafting once the deposit is in.", r.Category.View()),
		},
		Details: []emails.Detail{
			{Label: "Price", Value: emails.EGP(q.Price)},
			{Label: "Deposit", Value: fmt.Sprintf("%s (%s%%)", emails.EGP(q.DepositAmount()), strconv.FormatFloat(q.DepositPercent, 'f', -1, 64))},
			{Label: "Crafting time", Value: fmt.Sprintf("about %d days", q.LeadTimeDays)},
			{Label: "Valid until", Value: q.ValidUntil.Format("2 Jan 2006")},
		},
		Action:   requestAction(en, r, "Review the quote"),
		Footnote: "Shipping is added when you accept, based on where we deliver.",
	}
	if q.Note != "" {
		em.Paragraphs = append(em.Paragraphs, q.Note)
	}
	return em
}

func staffMessageEmail(en env, r *customrequest.CustomRequest, m customrequest.Message) emails.Email {
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("New message about your request %s", r.RefView()),
		Preheader:  excerpt(m.Body, 90),
		Greeting:   greeting(r.CustomerName),
		Heading:    "The atelier wrote to you",
		Paragraphs: []string{m.Body},
		Action:     requestAction(en, r, "Reply"),
	}
}

func requestDeclinedEmail(en env, r *customrequest.CustomRequest) emails.Email {
	em := emails.Email{
		Store:    en.store,
		Subject:  fmt.Sprintf("About your custom request %s", r.RefView()),
		Greeting: greeting(r.CustomerName),
		Heading:  "We can't take this one on",
		Paragraphs: []string{
			"Thank you for thinking of us. Unfortunately we can't make this piece for you.",
		},
		Action: &emails.Action{Label: "Browse the shop", URL: en.link("/products")},
	}
	if r.CloseNote != "" {
		em.Details = []emails.Detail{{Label: "Why", Value: r.CloseNote}}
	}
	return em
}

// Staff emails.

func newRequestEmail(en env, r *customrequest.CustomRequest) emails.Email {
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("New custom request %s from %s", r.RefView(), r.CustomerName),
		Preheader:  excerpt(r.Description, 90),
		Heading:    "New custom request",
		Paragraphs: []string{r.Description},
		Details:    requestDetails(r),
		Action:     requestDashAction(en, r),
	}
}

func customerMessageEmail(en env, r *customrequest.CustomRequest, m customrequest.Message) emails.Email {
	return emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("New message on request %s from %s", r.RefView(), m.AuthorName),
		Preheader:  excerpt(m.Body, 90),
		Heading:    "New message from " + m.AuthorName,
		Paragraphs: []string{m.Body},
		Action:     requestDashAction(en, r),
	}
}

func requestWithdrawnEmail(en env, r *customrequest.CustomRequest) emails.Email {
	verb, what := "canceled", "canceled their request"
	if r.Status == customrequest.StatusDeclined {
		verb, what = "declined", "declined the quote for"
	}
	em := emails.Email{
		Store:      en.store,
		Subject:    fmt.Sprintf("Request %s was %s", r.RefView(), verb),
		Heading:    "A customer backed out",
		Paragraphs: []string{fmt.Sprintf("%s %s %s.", r.CustomerName, what, r.RefView())},
		Action:     requestDashAction(en, r),
	}
	if r.CloseNote != "" {
		em.Details = []emails.Detail{{Label: "Reason", Value: r.CloseNote}}
	}
	return em
}
