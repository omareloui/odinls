package notifications_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/omareloui/phryx/internal/application/core/client"
	"github.com/omareloui/phryx/internal/application/core/order"
	"github.com/omareloui/phryx/internal/application/core/settings"
	settings_mock "github.com/omareloui/phryx/internal/application/core/settings/mocks"
	"github.com/omareloui/phryx/internal/application/core/shipping"
	"github.com/omareloui/phryx/internal/application/core/user"
	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/omareloui/phryx/internal/notifications"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// fakeNotifier records messages, failing the first failures sends.
type fakeNotifier struct {
	mu       sync.Mutex
	failures int
	calls    int
	sent     []interfaces.Message
	block    chan struct{}
}

func (f *fakeNotifier) Notify(_ context.Context, m interfaces.Message) error {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failures > 0 {
		f.failures--
		return errors.New("smtp down")
	}
	f.sent = append(f.sent, m)
	return nil
}

func (f *fakeNotifier) Sent() []interfaces.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]interfaces.Message(nil), f.sent...)
}

func (f *fakeNotifier) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func storeSettings(t *testing.T, s *settings.StoreSettings) *settings_mock.MockSettingsService {
	m := settings_mock.NewMockSettingsService(t)
	m.EXPECT().GetStoreSettings(mock.Anything, mock.Anything).Return(s, nil).Maybe()
	return m
}

var store = &settings.StoreSettings{
	SiteURL: "https://phryx.test/", Email: "hello@phryx.test", Address: "5 Atelier St, Cairo",
	InstaPay: "phryx@instapay", VodafoneCash: "01001234567",
}

func newDispatcher(t *testing.T, n *fakeNotifier, cfg notifications.Config) *notifications.Dispatcher {
	if cfg.Backoff == 0 {
		cfg.Backoff = time.Millisecond
	}
	d := notifications.New(n, storeSettings(t, store), cfg)
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	return d
}

// flush waits for the queued emails.
func flush(t *testing.T, d *notifications.Dispatcher) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, d.Close(ctx))
}

func storefrontOrder() *order.Order {
	return &order.Order{
		ID: "665dbe5ac352603c7e73da4f", Ref: "ABCD1234",
		CustomerName: "Jane Doe", CustomerEmail: "jane@example.com", CustomerPhone: "01001234567",
		Status: order.StatusPendingConfirmation, Source: order.SourceStorefront,
		ShippingMethod: shipping.Delivery,
		ShippingAddress: &client.Address{
			Governorate: shipping.Cairo, City: "Nasr City", Street: "12 Abbas St", Phone: "01001234567",
		},
		ShippingDays: 3,
		Items: []order.Item{{
			Quantity: 2,
			Snapshot: order.ItemSnapshot{ProductName: "Minimal Wallet", VariantName: "Black", Price: 300},
		}},
		PriceAddons: []order.PriceAddon{{Kind: order.PriceAddonKindShipping, Amount: 50}},
		Deposit:     order.Deposit{Percent: 50, Amount: 300, Status: order.DepositAwaiting},
	}
}

func byRecipient(msgs []interfaces.Message, to string) (interfaces.Message, bool) {
	for _, m := range msgs {
		for _, r := range m.To {
			if r == to {
				return m, true
			}
		}
	}
	return interfaces.Message{}, false
}

func TestOrderPlaced(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{AdminEmails: []string{"admin@phryx.test", "owner@phryx.test"}})
	d.Handle(context.Background(), order.Placed{Order: storefrontOrder()})
	flush(t, d)

	sent := n.Sent()
	require.Len(t, sent, 2)

	cust, ok := byRecipient(sent, "jane@example.com")
	require.True(t, ok)
	assert.Equal(t, "We received your order ABCD-1234", cust.Subject)
	for _, body := range []string{cust.Text, cust.HTML} {
		assert.Contains(t, body, "Hi Jane,")
		assert.Contains(t, body, "phryx@instapay", "transfer details for the deposit")
		assert.Contains(t, body, "https://phryx.test/account/orders/ABCD1234")
		assert.Contains(t, body, "Minimal Wallet")
		assert.Contains(t, body, "650 EGP", "total")
		assert.Contains(t, body, "12 Abbas St, Nasr City, Cairo")
	}
	assert.True(t, strings.HasPrefix(cust.HTML, "<!doctype html>") || strings.HasPrefix(cust.HTML, "<!DOCTYPE html>"))

	adm, ok := byRecipient(sent, "admin@phryx.test")
	require.True(t, ok)
	assert.Equal(t, []string{"admin@phryx.test", "owner@phryx.test"}, adm.To)
	assert.Contains(t, adm.Subject, "New order ABCD-1234")
	assert.Contains(t, adm.Text, "https://phryx.test/dashboard/orders/665dbe5ac352603c7e73da4f")
	assert.Contains(t, adm.Text, "jane@example.com")
}

func TestNoRecipients(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{})
	ord := storefrontOrder()
	ord.CustomerEmail = ""
	d.Handle(context.Background(), order.Placed{Order: ord})
	d.Handle(context.Background(), order.ProofUploaded{Order: ord})
	flush(t, d)
	assert.Empty(t, n.Sent())
}

func TestStatusChanged(t *testing.T) {
	cases := []struct {
		status  order.StatusEnum
		pickup  bool
		subject string
		body    string
	}{
		{order.StatusConfirmed, false, "Order ABCD-1234 is confirmed", "scheduled it for crafting"},
		{order.StatusInProgress, false, "Order ABCD-1234 is being crafted", "started on your order"},
		{order.StatusShipping, false, "Order ABCD-1234 is on its way", "within 3 days"},
		{order.StatusShipping, true, "Order ABCD-1234 is ready for pickup", "5 Atelier St, Cairo"},
		{order.StatusCompleted, false, "Order ABCD-1234 is complete", "Thank you"},
		{order.StatusPendingShipment, false, "", ""},
	}
	for _, c := range cases {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, notifications.Config{AdminEmails: []string{"admin@phryx.test"}})
		ord := storefrontOrder()
		ord.Status = c.status
		if c.pickup {
			ord.ShippingMethod, ord.ShippingAddress = shipping.Pickup, nil
		}
		d.Handle(context.Background(), order.StatusChanged{Order: ord, From: order.StatusPendingConfirmation})
		flush(t, d)

		sent := n.Sent()
		if c.subject == "" {
			assert.Empty(t, sent, c.status)
			continue
		}
		require.Len(t, sent, 1, c.status)
		assert.Equal(t, []string{"jane@example.com"}, sent[0].To)
		assert.Equal(t, c.subject, sent[0].Subject)
		assert.Contains(t, sent[0].Text, c.body)
	}
}

func TestShippingMentionsCashDue(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{})
	ord := storefrontOrder()
	ord.Status = order.StatusShipping
	ord.ReceivedAmounts = []order.ReceivedAmount{{Amount: 300, Date: time.Now()}}
	d.Handle(context.Background(), order.StatusChanged{Order: ord})
	flush(t, d)
	require.Len(t, n.Sent(), 1)
	assert.Contains(t, n.Sent()[0].Text, "350 EGP ready in cash")
}

func TestCanceled(t *testing.T) {
	t.Run("by the customer: customer and admins, refund pending", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, notifications.Config{AdminEmails: []string{"admin@phryx.test"}})
		ord := storefrontOrder()
		ord.Status = order.StatusCanceled
		ord.CanceledBy = order.CanceledByCustomer
		ord.Deposit.Status = order.DepositRefundPending
		ord.StatusHistory = []order.StatusChange{{Status: order.StatusCanceled, Note: "changed my mind"}}
		d.Handle(context.Background(), order.Canceled{Order: ord})
		flush(t, d)

		sent := n.Sent()
		require.Len(t, sent, 2)
		cust, _ := byRecipient(sent, "jane@example.com")
		assert.Contains(t, cust.Text, "As you asked")
		assert.Contains(t, cust.Text, "We'll refund your 300 EGP deposit")
		adm, _ := byRecipient(sent, "admin@phryx.test")
		assert.Contains(t, adm.Text, "changed my mind")
		assert.Contains(t, adm.Text, "record the refund")
	})

	t.Run("by staff: customer only, forfeited, with the reason", func(t *testing.T) {
		n := &fakeNotifier{}
		d := newDispatcher(t, n, notifications.Config{AdminEmails: []string{"admin@phryx.test"}})
		ord := storefrontOrder()
		ord.Status = order.StatusCanceled
		ord.CanceledBy = order.CanceledByStaff
		ord.Deposit.Status = order.DepositForfeited
		ord.StatusHistory = []order.StatusChange{{Status: order.StatusCanceled, Note: "out of leather"}}
		d.Handle(context.Background(), order.Canceled{Order: ord})
		flush(t, d)

		sent := n.Sent()
		require.Len(t, sent, 1)
		assert.Equal(t, []string{"jane@example.com"}, sent[0].To)
		assert.Contains(t, sent[0].Text, "we had to cancel")
		assert.Contains(t, sent[0].Text, "out of leather")
		assert.Contains(t, sent[0].Text, "isn't refundable")
	})
}

func TestDepositAndRefundEmails(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{AdminEmails: []string{"admin@phryx.test"}})
	ord := storefrontOrder()

	ord.Deposit.Status = order.DepositProofSubmitted
	ord.PaymentProofs = []order.Proof{{ID: "p1", Note: "sent from Ahmed's phone"}}
	d.Handle(context.Background(), order.ProofUploaded{Order: ord})

	rej := *ord
	rej.Deposit.Status, rej.Deposit.RejectionNote = order.DepositAwaiting, "amount doesn't match"
	d.Handle(context.Background(), order.DepositRejected{Order: &rej})

	conf := *ord
	conf.Deposit.Status, conf.Status = order.DepositConfirmed, order.StatusConfirmed
	d.Handle(context.Background(), order.DepositReceived{Order: &conf})

	d.Handle(context.Background(), order.RefundRecorded{Order: ord, Refund: order.Refund{Amount: 300, Method: order.RefundInstaPay}})
	flush(t, d)

	subjects := map[string]interfaces.Message{}
	for _, m := range n.Sent() {
		subjects[m.Subject] = m
	}
	require.Len(t, subjects, 4)

	proof := subjects["Deposit proof for order ABCD-1234"]
	assert.Equal(t, []string{"admin@phryx.test"}, proof.To)
	assert.Contains(t, proof.Text, "sent from Ahmed's phone")

	assert.Contains(t, subjects["We couldn't confirm your deposit for order ABCD-1234"].Text, "amount doesn't match")
	assert.Contains(t, subjects["Deposit received for order ABCD-1234"].Text, "Your order is confirmed")
	assert.Contains(t, subjects["Your refund for order ABCD-1234 was sent"].Text, "InstaPay")
}

func TestAccountEmails(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{BaseURL: "https://ignored.test"})
	d.Handle(context.Background(), user.VerificationRequested{Name: user.Name{First: "Jane"}, Email: "jane@example.com", Token: "a+b/c"})
	d.Handle(context.Background(), user.PasswordResetRequested{Name: user.Name{First: "Jane"}, Email: "jane@example.com", Token: "tok"})
	flush(t, d)

	sent := n.Sent()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[0].Text, "https://phryx.test/verify-email?token=a%2Bb%2Fc", "site URL from the settings, token escaped")
	assert.Contains(t, sent[1].Text, "https://phryx.test/reset-password?token=tok")
}

func TestBaseURLFallback(t *testing.T) {
	n := &fakeNotifier{}
	d := notifications.New(n, storeSettings(t, &settings.StoreSettings{}), notifications.Config{BaseURL: "http://localhost:3000/"})
	d.Handle(context.Background(), user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"})
	flush(t, d)
	require.Len(t, n.Sent(), 1)
	assert.Contains(t, n.Sent()[0].Text, "http://localhost:3000/reset-password?token=tok")
	assert.Contains(t, n.Sent()[0].Text, "Hello,")
}

func TestRetries(t *testing.T) {
	t.Run("retries until it's sent", func(t *testing.T) {
		n := &fakeNotifier{failures: 2}
		d := newDispatcher(t, n, notifications.Config{MaxAttempts: 4})
		d.Handle(context.Background(), user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"})
		require.Eventually(t, func() bool { return len(n.Sent()) == 1 }, 5*time.Second, time.Millisecond)
		assert.Equal(t, 3, n.Calls())
	})

	t.Run("gives up after max attempts", func(t *testing.T) {
		n := &fakeNotifier{failures: 10}
		d := newDispatcher(t, n, notifications.Config{MaxAttempts: 3})
		d.Handle(context.Background(), user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"})
		require.Eventually(t, func() bool { return n.Calls() == 3 }, 5*time.Second, time.Millisecond)
		flush(t, d)
		assert.Equal(t, 3, n.Calls())
		assert.Empty(t, n.Sent())
	})

	t.Run("close cuts retry waits short", func(t *testing.T) {
		n := &fakeNotifier{failures: 10}
		d := newDispatcher(t, n, notifications.Config{MaxAttempts: 5, Backoff: time.Hour})
		d.Handle(context.Background(), user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"})
		require.Eventually(t, func() bool { return n.Calls() == 1 }, 5*time.Second, time.Millisecond)
		flush(t, d)
		assert.Equal(t, 1, n.Calls())
	})
}

func TestQueueFullDrops(t *testing.T) {
	n := &fakeNotifier{block: make(chan struct{})}
	d := newDispatcher(t, n, notifications.Config{Workers: 1, QueueSize: 1})
	ev := user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"}
	// One taken by the (blocked) worker, one queued, the rest dropped.
	for range 5 {
		d.Handle(context.Background(), ev)
	}
	close(n.block)
	flush(t, d)
	assert.LessOrEqual(t, len(n.Sent()), 2)
	assert.GreaterOrEqual(t, len(n.Sent()), 1)
}

func TestHandleAfterCloseDoesNotPanic(t *testing.T) {
	n := &fakeNotifier{}
	d := newDispatcher(t, n, notifications.Config{})
	flush(t, d)
	assert.NotPanics(t, func() {
		d.Handle(context.Background(), user.PasswordResetRequested{Email: "jane@example.com", Token: "tok"})
	})
	assert.Empty(t, n.Sent())
}
