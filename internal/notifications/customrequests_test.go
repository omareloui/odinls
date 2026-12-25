package notifications_test

import (
	"context"
	"testing"
	"time"

	"github.com/omareloui/phryx/internal/application/core/customrequest"
	"github.com/omareloui/phryx/internal/application/core/product"
	"github.com/omareloui/phryx/internal/notifications"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func customRequest() *customrequest.CustomRequest {
	return &customrequest.CustomRequest{
		ID: "665dbe5ac352603c7e73da50", Ref: "REQ12345",
		CustomerName: "Jane Doe", CustomerEmail: "jane@example.com",
		Category: product.Wallets, Description: "A bifold wallet with my initials.",
		Budget: "1500", Status: customrequest.StatusRequested,
	}
}

func TestCustomRequestEmails(t *testing.T) {
	admins := notifications.Config{AdminEmails: []string{"admin@phryx.test"}}

	t.Run("submitted: customer and staff", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, admins)
		d.Handle(context.Background(), customrequest.Submitted{Request: customRequest()})
		flush(t, d)

		cust, ok := byRecipient(n.Sent(), "jane@example.com")
		require.True(t, ok)
		assert.Equal(t, "We received your custom request REQ1-2345", cust.Subject)
		assert.Contains(t, cust.Text, "https://phryx.test/account/requests/REQ12345")

		adm, ok := byRecipient(n.Sent(), "admin@phryx.test")
		require.True(t, ok)
		assert.Contains(t, adm.Subject, "New custom request REQ1-2345 from Jane Doe")
		assert.Contains(t, adm.Text, "A bifold wallet with my initials.")
		assert.Contains(t, adm.Text, "https://phryx.test/dashboard/requests/665dbe5ac352603c7e73da50")
	})

	t.Run("quoted", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, admins)
		r := customRequest()
		r.Status = customrequest.StatusQuoted
		r.Quote = &customrequest.Quote{Price: 1200, DepositPercent: 50, LeadTimeDays: 10, ValidUntil: time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC), Note: "Includes a gift box."}
		d.Handle(context.Background(), customrequest.Quoted{Request: r})
		flush(t, d)

		require.Len(t, n.Sent(), 1)
		m := n.Sent()[0]
		assert.Equal(t, []string{"jane@example.com"}, m.To)
		for _, s := range []string{"1,200 EGP", "600 EGP", "10 days", "7 Jan 2027", "Includes a gift box.", "Review the quote"} {
			assert.Contains(t, m.Text, s)
		}
	})

	t.Run("messages go to the other side", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, admins)
		d.Handle(context.Background(), customrequest.MessagePosted{Request: customRequest(), Message: customrequest.Message{FromStaff: true, Body: "Which color?"}})
		d.Handle(context.Background(), customrequest.MessagePosted{Request: customRequest(), Message: customrequest.Message{AuthorName: "Jane Doe", Body: "Brown please"}})
		flush(t, d)

		cust, ok := byRecipient(n.Sent(), "jane@example.com")
		require.True(t, ok)
		assert.Contains(t, cust.Text, "Which color?")
		adm, ok := byRecipient(n.Sent(), "admin@phryx.test")
		require.True(t, ok)
		assert.Contains(t, adm.Text, "Brown please")
	})

	t.Run("closed", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, admins)
		staff := customRequest()
		staff.Status, staff.ClosedBy, staff.CloseNote = customrequest.StatusDeclined, customrequest.ClosedByStaff, "No exotic leathers"
		cust := customRequest()
		cust.Status, cust.ClosedBy = customrequest.StatusDeclined, customrequest.ClosedByCustomer
		d.Handle(context.Background(), customrequest.Closed{Request: staff})
		d.Handle(context.Background(), customrequest.Closed{Request: cust})
		d.Handle(context.Background(), customrequest.Accepted{Request: cust})
		flush(t, d)

		require.Len(t, n.Sent(), 2, "accepting sends nothing itself")
		c, ok := byRecipient(n.Sent(), "jane@example.com")
		require.True(t, ok)
		assert.Contains(t, c.Text, "No exotic leathers")
		a, ok := byRecipient(n.Sent(), "admin@phryx.test")
		require.True(t, ok)
		assert.Equal(t, "Request REQ1-2345 was declined", a.Subject)
	})
}
