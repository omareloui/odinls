// Package emails renders the transactional emails: one layout, filled from
// an Email, as HTML (inline styles only, table layout) and plain text.
package emails

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// markPath is the header mark, a chalk PNG for the cobalt band.
const markPath = "/images/brand/mark-email-chalk.png"

// Store is the sender's details, for the header and footer.
type Store struct {
	Name string
	// Descriptor sits under the name in the header (e.g. "Leather Atelier").
	Descriptor string
	// Domain and Handle sign the footer (e.g. "byphryx.com", "@byphryx").
	Domain string
	Handle string
	// BaseURL is the site's origin, without a trailing slash.
	BaseURL  string
	Email    string
	WhatsApp string
	Address  string
}

// Email is the content of one email.
type Email struct {
	Store   Store
	Subject string
	// Preheader is the preview line inbox lists show after the subject.
	Preheader string
	Greeting  string
	Heading   string
	// Paragraphs come before the details and order.
	Paragraphs []string
	Details    []Detail
	Order      *OrderSummary
	Action     *Action
	// Footnote is small print after the action.
	Footnote string
}

// Detail is a labeled value (e.g. "InstaPay: phryx@instapay").
type Detail struct {
	Label string
	Value string
}

// Action is the email's button.
type Action struct {
	Label string
	URL   string
}

// OrderSummary is the order table.
type OrderSummary struct {
	Ref      string
	Lines    []Line
	Subtotal float64
	// Shipping is the shipping fee; ShippingLabel how it's delivered.
	Shipping      float64
	ShippingLabel string
	Total         float64
	// Deposit is the upfront part (0 = none); BalanceDue the rest.
	Deposit    float64
	BalanceDue float64
}

// Line is an order line.
type Line struct {
	Name   string
	Detail string
	Qty    int
	Total  float64
}

// Render returns the email's HTML and plain-text bodies.
func (e Email) Render(ctx context.Context) (html, text string, err error) {
	var b strings.Builder
	if err := layout(e).Render(ctx, &b); err != nil {
		return "", "", fmt.Errorf("rendering the %q email: %w", e.Subject, err)
	}
	return b.String(), e.Text(), nil
}

// Text is the plain-text version.
func (e Email) Text() string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }

	if e.Greeting != "" {
		line(e.Greeting)
		line("")
	}
	if e.Heading != "" {
		line(e.Heading)
		line(strings.Repeat("=", len([]rune(e.Heading))))
		line("")
	}
	for _, p := range e.Paragraphs {
		line(p)
		line("")
	}
	if len(e.Details) > 0 {
		for _, d := range e.Details {
			line(d.Label + ": " + d.Value)
		}
		line("")
	}
	if o := e.Order; o != nil {
		line("Order " + o.Ref)
		for _, l := range o.Lines {
			name := l.Name
			if l.Detail != "" {
				name += " (" + l.Detail + ")"
			}
			line(fmt.Sprintf("- %d × %s: %s", l.Qty, name, EGP(l.Total)))
		}
		for _, r := range o.totals() {
			line(r.Label + ": " + r.Value)
		}
		line("")
	}
	if e.Action != nil {
		line(e.Action.Label + ": " + e.Action.URL)
		line("")
	}
	if e.Footnote != "" {
		line(e.Footnote)
		line("")
	}
	line("-- ")
	line(e.Store.signature())
	for _, s := range e.Store.contact() {
		line(s)
	}
	return b.String()
}

// totals are the summary rows under the order lines.
func (o *OrderSummary) totals() []Detail {
	rows := []Detail{{"Subtotal", EGP(o.Subtotal)}}
	if o.ShippingLabel != "" || o.Shipping > 0 {
		v := EGP(o.Shipping)
		if o.Shipping == 0 {
			v = "Free"
		}
		label := "Shipping"
		if o.ShippingLabel != "" {
			label += " (" + o.ShippingLabel + ")"
		}
		rows = append(rows, Detail{label, v})
	}
	rows = append(rows, Detail{"Total", EGP(o.Total)})
	if o.Deposit > 0 {
		rows = append(rows,
			Detail{"Deposit", EGP(o.Deposit)},
			Detail{"Due on delivery", EGP(o.BalanceDue)},
		)
	}
	return rows
}

// signature is the footer's brand line: "Phryx · byphryx.com · @byphryx".
func (s Store) signature() string {
	parts := []string{}
	for _, p := range []string{s.Name, s.Domain, s.Handle} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " · ")
}

// homeURL is where the header links: the site, else the brand domain.
func (s Store) homeURL() string {
	switch {
	case s.BaseURL != "":
		return s.BaseURL
	case s.Domain != "":
		return "https://" + s.Domain
	}
	return "#"
}

// contact is the store settings' contact lines, under the signature.
func (s Store) contact() []string {
	var out []string
	if s.Email != "" {
		out = append(out, s.Email)
	}
	if s.WhatsApp != "" {
		out = append(out, "WhatsApp +"+s.WhatsApp)
	}
	if s.Address != "" {
		out = append(out, s.Address)
	}
	return out
}

// EGP formats an amount like "1,250 EGP", keeping piastres only when there
// are any.
func EGP(amount float64) string {
	neg := amount < 0
	amount = math.Abs(math.Round(amount*100) / 100)
	whole := int64(amount)
	frac := int64(math.Round((amount - float64(whole)) * 100))

	digits := strconv.FormatInt(whole, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	if frac > 0 {
		fmt.Fprintf(&b, ".%02d", frac)
	}
	return b.String() + " EGP"
}

func qty(n int) string {
	return strconv.Itoa(n)
}

func totalStyle(strong, first bool) string {
	s := "padding:6px 0 0;font-size:14px;color:" + cMuted + ";"
	if first {
		s = "padding:12px 0 0;font-size:14px;color:" + cMuted + ";"
	}
	if strong {
		s += "font-weight:500;color:" + cInk + ";"
	}
	return s
}
