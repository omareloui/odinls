package email

import (
	"context"

	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

// LogNotifier logs messages instead of sending them, for development
// without an SMTP server. The text body is logged whole (links included), so
// don't use it in production.
type LogNotifier struct{}

var _ interfaces.Notifier = LogNotifier{}

func (LogNotifier) Notify(ctx context.Context, m interfaces.Message) error {
	logger.FromCtx(ctx).Info("email (not sent: SMTP is off)",
		zap.Strings("to", m.To),
		zap.String("subject", m.Subject),
		zap.String("text", m.Text),
	)
	return nil
}
