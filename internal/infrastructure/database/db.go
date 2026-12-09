package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"lambda/internal/domain/models"
	"lambda/internal/utils/logger"

	"go.uber.org/zap"

	"github.com/golang-migrate/migrate/v4"
	migratedb "github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/database/sqlite"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

type DB struct {
	conn   *sql.DB
	driver string
}

func (db *DB) Conn() *sql.DB {
	return db.conn
}

func NewPostgresDB(cfg models.Config) (*sql.DB, error) {
	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database, cfg.SSLMode,
	)

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Configure connection pool
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	// Verify connection with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return db, nil
}

func Connect(cfg models.Config) (*DB, error) {
	logger.Log.Debug("Connecting to database...", zap.String("host", cfg.Host), zap.String("dbname", cfg.Database))

	db, err := NewPostgresDB(cfg)
	if err != nil {
		return nil, err
	}

	return &DB{conn: db, driver: "postgres"}, nil
}

func ConnectSQLite(path string) (*DB, error) {
	logger.Log.Debug("Connecting to SQLite database...", zap.String("path", path))
	db, err := sql.Open("sqlite", path)
	if err != nil {
		logger.Log.Error("Failed to open SQLite database connection", zap.Error(err))
		return nil, err
	}

	if err := db.Ping(); err != nil {
		return nil, err
	}

	return &DB{conn: db, driver: "sqlite"}, nil
}

func (db *DB) RunMigrations(migrationsPath string) error {
	logger.Log.Info("Running database migrations...", zap.String("path", migrationsPath), zap.String("driver", db.driver))

	var driver migratedb.Driver
	var err error

	if db.driver == "postgres" {
		driver, err = postgres.WithInstance(db.conn, &postgres.Config{})
	} else if db.driver == "sqlite" {
		driver, err = sqlite.WithInstance(db.conn, &sqlite.Config{})
	}

	if err != nil {
		return fmt.Errorf("could not create migration driver: %w", err)
	}

	m, err := migrate.NewWithDatabaseInstance(
		"file://"+migrationsPath,
		db.driver, driver)
	if err != nil {
		return fmt.Errorf("could not create migration instance: %w", err)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("could not run migrations: %w", err)
	}

	if err == migrate.ErrNoChange {
		logger.Log.Info("No database migrations to apply")
	} else {
		logger.Log.Info("Database migrations applied successfully")
	}

	return nil
}

func (db *DB) SaveFunction(f models.Function) error {
	logger.Log.Debug("Saving function...", zap.String("name", f.Name))
	execData, _ := json.Marshal(f.Execution)
	resData, _ := json.Marshal(f.Resources)
	envData, _ := json.Marshal(f.Env)

	query := `
	INSERT INTO functions (name,id,  arn, user_id, type, image, execution, resources, env, timeout_ms, description, provisioned_concurrency, sha256, region, runtime,handler, timeout, memory, version)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
	ON CONFLICT (name) DO UPDATE SET
	id=EXCLUDED.id,	
	arn = EXCLUDED.arn,
		user_id = EXCLUDED.user_id,
		type = EXCLUDED.type,
		image = EXCLUDED.image,
		execution = EXCLUDED.execution,
		resources = EXCLUDED.resources,
		env = EXCLUDED.env,
		timeout_ms = EXCLUDED.timeout_ms,
		description = EXCLUDED.description,
		provisioned_concurrency = EXCLUDED.provisioned_concurrency,
		sha256 =EXCLUDED.sha256,
		region =EXCLUDED.region,
		runtime =EXCLUDED.runtime,
		handler =EXCLUDED.handler,
		timeout =EXCLUDED.timeout,
		version=EXCLUDED.version,
		memory =EXCLUDED.memory;`

	_, err := db.conn.Exec(query, f.Name, f.ID, f.ARN, f.UserID, f.Type, f.Image, execData, resData, envData, f.TimeoutMS, f.Description, f.ProvisionedConcurrency, f.Sha256, f.Region, f.Runtime, f.Handler, f.TimeoutMS, f.MemoryMb, f.Version)
	if err != nil {
		logger.Log.Error("Failed to save function", zap.String("name", f.Name), zap.Error(err))
		return err
	}
	return nil
}

func (db *DB) GetFunction(id string, userID string) (*models.Function, error) {
	logger.Log.Debug("Fetching function...", zap.String("name", id), zap.String("userID", userID))
	if userID == "" {
		return nil, fmt.Errorf("function owner is required")
	}
	query := `SELECT id, name, arn, user_id, type, image, execution, resources, env, timeout_ms, description, provisioned_concurrency, sha256, memory, version FROM functions WHERE id = $1 AND user_id = $2`
	return db.getFunction(query, []any{id, userID}, id, userID)
}

func (db *DB) GetFunctionByID(id string) (*models.Function, error) {
	query := `SELECT id, name, arn, user_id, type, image, execution, resources, env, timeout_ms, description, provisioned_concurrency, sha256, memory, version FROM functions WHERE id = $1`
	return db.getFunction(query, []any{id}, id, "")
}

func (db *DB) getFunction(query string, args []any, id, userID string) (*models.Function, error) {
	var f models.Function
	var image, uID, desc, arn sql.NullString
	var execData, resData, envData []byte

	err := db.conn.QueryRow(query, args...).Scan(&f.ID, &f.Name, &arn, &uID, &f.Type, &image, &execData, &resData, &envData, &f.TimeoutMS, &desc, &f.ProvisionedConcurrency, &f.Sha256, &f.MemoryMb, &f.Version)
	if err != nil {
		if err == sql.ErrNoRows {
			logger.Log.Warn("Function not found", zap.String("name", id), zap.String("userID", userID))
		} else {
			logger.Log.Error("Failed to get function", zap.String("name", id), zap.Error(err))
		}
		return nil, err
	}
	f.Image = image.String
	f.UserID = uID.String
	f.ARN = arn.String

	json.Unmarshal(execData, &f.Execution)
	json.Unmarshal(resData, &f.Resources)
	json.Unmarshal(envData, &f.Env)
	f.Description = desc.String

	return &f, nil
}

type LambdaBillingOutboxRow struct {
	EventID string
	Payload []byte
}

func (db *DB) InsertLambdaBillingOutbox(ctx context.Context, eventID string, payload []byte) (bool, error) {
	result, err := db.conn.ExecContext(ctx, `
		INSERT INTO lambda_billing_outbox (event_id, payload)
		VALUES ($1, $2)
		ON CONFLICT (event_id) DO NOTHING`, eventID, string(payload))
	if err != nil {
		return false, fmt.Errorf("insert Lambda billing outbox event: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check Lambda billing outbox insert: %w", err)
	}
	return inserted == 1, nil
}

func (db *DB) PendingLambdaBillingOutbox(ctx context.Context, limit int) ([]LambdaBillingOutboxRow, error) {
	rows, err := db.conn.QueryContext(ctx, `
		SELECT event_id, payload
		FROM lambda_billing_outbox
		WHERE delivered = FALSE
		ORDER BY created_at
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("query Lambda billing outbox: %w", err)
	}
	defer rows.Close()

	var pending []LambdaBillingOutboxRow
	for rows.Next() {
		var row LambdaBillingOutboxRow
		if err := rows.Scan(&row.EventID, &row.Payload); err != nil {
			return nil, fmt.Errorf("scan Lambda billing outbox row: %w", err)
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Lambda billing outbox: %w", err)
	}
	return pending, nil
}

func (db *DB) MarkLambdaBillingOutboxDelivered(ctx context.Context, eventID string) error {
	result, err := db.conn.ExecContext(ctx, `
		UPDATE lambda_billing_outbox
		SET delivered = TRUE, delivered_at = NOW()
		WHERE event_id = $1 AND delivered = FALSE`, eventID)
	if err != nil {
		return fmt.Errorf("mark Lambda billing event delivered: %w", err)
	}
	if count, err := result.RowsAffected(); err == nil && count == 0 {
		logger.Log.Debug("Lambda billing event already delivered", zap.String("event_id", eventID))
	}
	return nil
}

func (db *DB) GetFunctionByARN(arn string, userID string) (*models.Function, error) {
	logger.Log.Debug("Fetching function by ARN...", zap.String("arn", arn), zap.String("userID", userID))
	query := `SELECT id, name, arn, user_id, type, image, execution, resources, env, timeout_ms, description, provisioned_concurrency, sha256 FROM functions WHERE arn = $1 AND user_id = $2`
	var f models.Function
	var image, uID, desc, savedArn sql.NullString
	var execData, resData, envData []byte

	err := db.conn.QueryRow(query, arn, userID).Scan(&f.ID, &f.Name, &savedArn, &uID, &f.Type, &image, &execData, &resData, &envData, &f.TimeoutMS, &desc, &f.ProvisionedConcurrency, &f.Sha256)
	if err != nil {
		if err == sql.ErrNoRows {
			logger.Log.Warn("Function not found by ARN", zap.String("arn", arn), zap.String("userID", userID))
		} else {
			logger.Log.Error("Failed to get function by ARN", zap.String("arn", arn), zap.Error(err))
		}
		return nil, err
	}
	f.Image = image.String
	f.UserID = uID.String
	f.ARN = savedArn.String

	json.Unmarshal(execData, &f.Execution)
	json.Unmarshal(resData, &f.Resources)
	json.Unmarshal(envData, &f.Env)
	f.Description = desc.String

	return &f, nil
}

func (db *DB) UpdateFunctionConfig(name string, userID string, memory int, timeout int, description string) error {
	logger.Log.Debug("Updating function config...", zap.String("name", name), zap.String("userID", userID))

	// Get existing function to keep its other resource fields (like CPU)
	fn, err := db.GetFunction(name, userID)
	if err != nil {
		return err
	}

	fn.Resources.Memory = memory
	fn.TimeoutMS = timeout * 1000 // Convert seconds to ms
	fn.Description = description

	resData, _ := json.Marshal(fn.Resources)

	query := `UPDATE functions SET resources = $1, timeout_ms = $2, description = $3 WHERE id = $4 AND user_id = $5`
	_, err = db.conn.Exec(query, resData, fn.TimeoutMS, fn.Description, name, userID)
	return err
}

func (db *DB) UpdateProvisionedConcurrency(name string, userID string, concurrency int) error {
	logger.Log.Debug("Updating function provisioned concurrency...", zap.String("name", name), zap.Int("concurrency", concurrency))

	query := `UPDATE functions SET provisioned_concurrency = $1 WHERE name = $2 AND user_id = $3`
	_, err := db.conn.Exec(query, concurrency, name, userID)
	return err
}

func (db *DB) RecordMetric(m models.LambdaMetric) error {
	logger.Log.Debug("Recording lambda metric", zap.String("name", m.FunctionName), zap.String("status", m.Status))
	query := `INSERT INTO lambda_metrics (function_name, user_id, duration_ms, status, error_message) VALUES ($1, $2, $3, $4, $5)`
	_, err := db.conn.Exec(query, m.FunctionName, m.UserID, m.DurationMS, m.Status, m.ErrorMessage)
	if err != nil {
		logger.Log.Error("Failed to record metric", zap.Error(err))
	}
	return err
}

func (db *DB) GetMetrics(name string, userID string) (*models.LambdaMetricsResponse, error) {
	logger.Log.Debug("Fetching metrics", zap.String("name", name), zap.String("userID", userID))

	// 1. Basic Stats (Last 24h)
	statsQuery := `
		SELECT 
			COUNT(*), 
			COALESCE(AVG(duration_ms), 0), 
			COUNT(*) FILTER (WHERE status = 'error')
		FROM lambda_metrics 
		WHERE function_name = $1 AND user_id = $2 AND timestamp > NOW() - INTERVAL '24 hours'`

	var resp models.LambdaMetricsResponse
	err := db.conn.QueryRow(statsQuery, name, userID).Scan(&resp.Invocations, &resp.Duration, &resp.Errors)
	if err != nil {
		logger.Log.Error("Failed to scan metrics stats", zap.Error(err))
		return nil, err
	}

	// 2. Timeline (Last 24h, hourly buckets)
	timelineQuery := `
		SELECT 
			TO_CHAR(date_trunc('hour', timestamp), 'HH24:00'),
			COUNT(*)
		FROM lambda_metrics
		WHERE function_name = $1 AND user_id = $2 AND timestamp > NOW() - INTERVAL '24 hours'
		GROUP BY 1
		ORDER BY 1 ASC`

	rows, err := db.conn.Query(timelineQuery, name, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var p models.TimelinePoint
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			continue
		}
		resp.Timeline = append(resp.Timeline, p)
	}

	// Fill empty buckets if needed (optional for now, let frontend handle or fill on backend)
	return &resp, nil
}

func (db *DB) ListFunctionsByUser(userID string) ([]models.Function, error) {
	logger.Log.Debug("Listing functions for user...", zap.String("userID", userID))
	query := `SELECT id,name, arn, user_id, type, image, execution, resources, env, timeout_ms, description, provisioned_concurrency, sha256 FROM functions WHERE user_id = $1`

	rows, err := db.conn.Query(query, userID)
	if err != nil {
		logger.Log.Error("Failed to list functions", zap.String("userID", userID), zap.Error(err))
		return nil, err
	}
	defer rows.Close()

	var functions []models.Function
	for rows.Next() {
		var f models.Function
		var image, uID, desc, arn sql.NullString
		var execData, resData, envData []byte

		if err := rows.Scan(&f.ID, &f.Name, &arn, &uID, &f.Type, &image, &execData, &resData, &envData, &f.TimeoutMS, &desc, &f.ProvisionedConcurrency, &f.Sha256); err != nil {
			logger.Log.Error("Failed to scan function row", zap.Error(err))
			continue
		}
		f.Image = image.String
		f.UserID = uID.String
		f.Description = desc.String
		f.ARN = arn.String
		json.Unmarshal(execData, &f.Execution)
		json.Unmarshal(resData, &f.Resources)
		json.Unmarshal(envData, &f.Env)
		functions = append(functions, f)
	}

	return functions, nil
}

func (db *DB) GetApiKey(accessKeyID string) (*models.ApiKey, error) {
	logger.Log.Debug("Fetching API key from cache...", zap.String("accessKeyID", accessKeyID))
	query := `SELECT access_key_id, user_id, secret_key_hash, enabled, last_synced FROM api_keys WHERE access_key_id = $1`
	var k models.ApiKey
	err := db.conn.QueryRow(query, accessKeyID).Scan(&k.AccessKeyID, &k.UserID, &k.SecretKeyHash, &k.Enabled, &k.LastSynced)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		logger.Log.Error("Failed to get API key from cache", zap.Error(err))
		return nil, err
	}
	return &k, nil
}

func (db *DB) SaveApiKey(k models.ApiKey) error {
	logger.Log.Debug("Caching API key...", zap.String("accessKeyID", k.AccessKeyID))
	query := `
	INSERT INTO api_keys (access_key_id, user_id, secret_key_hash, enabled, last_synced)
	VALUES ($1, $2, $3, $4, $5)
	ON CONFLICT (access_key_id) DO UPDATE SET
		user_id = EXCLUDED.user_id,
		secret_key_hash = EXCLUDED.secret_key_hash,
		enabled = EXCLUDED.enabled,
		last_synced = EXCLUDED.last_synced;`

	_, err := db.conn.Exec(query, k.AccessKeyID, k.UserID, k.SecretKeyHash, k.Enabled, k.LastSynced)
	if err != nil {
		logger.Log.Error("Failed to save API key to cache", zap.Error(err))
		return err
	}
	return nil
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) Ping() error {
	return db.conn.Ping()
}
