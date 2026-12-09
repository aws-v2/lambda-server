package database

import (
	"context"
	"database/sql"
	"testing"
)

func TestLambdaBillingOutboxDeduplicatesEventIDs(t *testing.T) {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db := &DB{conn: conn, driver: "sqlite"}

	_, err = db.Conn().Exec(`
		CREATE TABLE lambda_billing_outbox (
			event_id TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			delivered BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delivered_at TIMESTAMP
		)`)
	if err != nil {
		t.Fatal(err)
	}

	first, err := db.InsertLambdaBillingOutbox(context.Background(), "invocation-1", []byte(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.InsertLambdaBillingOutbox(context.Background(), "invocation-1", []byte(`{"version":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if !first || second {
		t.Fatalf("insert results = (%t, %t), want (true, false)", first, second)
	}

	var count int
	if err := db.Conn().QueryRow(`SELECT COUNT(*) FROM lambda_billing_outbox`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("outbox row count = %d, want 1", count)
	}
}
