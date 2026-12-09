package application

import (
	"context"
	"strings"
	"time"

	"lambda/internal/infrastructure/database"
	"lambda/internal/infrastructure/event"
	"lambda/internal/metrics"
	"lambda/internal/utils/logger"

	"go.uber.org/zap"
)

const (
	lambdaBillingRelayInterval = time.Second
	lambdaBillingRelayBatch    = 100
)

func RunLambdaBillingOutboxRelay(ctx context.Context, db *database.DB, natsClient *event.NatsClient, prefix string) {
	ticker := time.NewTicker(lambdaBillingRelayInterval)
	defer ticker.Stop()

	subject := strings.TrimSuffix(prefix, ".") + ".billing.lambda.metrics"
	if strings.HasPrefix(subject, ".") {
		subject = strings.TrimPrefix(subject, ".")
	}
	streamReady := false
	relay := func() {
		if !streamReady {
			streamCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := natsClient.EnsureJetStreamStream(streamCtx, "LAMBDA_BILLING_USAGE", subject)
			cancel()
			if err != nil {
				logger.Log.Error("failed to ensure Lambda billing JetStream stream",
					zap.String("subject", subject),
					zap.Error(err),
				)
				return
			}
			streamReady = true
		}

		queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		rows, err := db.PendingLambdaBillingOutbox(queryCtx, lambdaBillingRelayBatch)
		cancel()
		if err != nil {
			logger.Log.Error("failed to query Lambda billing outbox", zap.Error(err))
			return
		}

		for _, row := range rows {
			publishCtx, publishCancel := context.WithTimeout(ctx, 5*time.Second)
			err := natsClient.PublishJetStream(publishCtx, subject, row.EventID, row.Payload)
			publishCancel()
			if err != nil {
				metrics.RecordLambdaBillingPublishFailure()
				logger.Log.Error("failed to publish Lambda billing event",
					zap.String("event_id", row.EventID),
					zap.String("subject", subject),
					zap.Error(err),
				)
				continue
			}

			markCtx, markCancel := context.WithTimeout(ctx, 5*time.Second)
			err = db.MarkLambdaBillingOutboxDelivered(markCtx, row.EventID)
			markCancel()
			if err != nil {
				metrics.RecordLambdaBillingPublishFailure()
				logger.Log.Error("failed to mark Lambda billing event delivered",
					zap.String("event_id", row.EventID),
					zap.Error(err),
				)
			}
		}
	}

	relay()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			relay()
		}
	}
}
