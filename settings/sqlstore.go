package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// DB is the part of *sql.DB and *sql.Tx the store uses.
type DB interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// SQLStore keeps settings in the service_configs table of a service (Postgres): the platform's row
// has no tenant_id, and (tenant_id, config_key) is unique.
type SQLStore struct{ DB DB }

var _ Store = SQLStore{}

// Load reads both rows with one query.
func (s SQLStore) Load(ctx context.Context, key string, tenantID uuid.UUID) (platform, tenant Fields, err error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT tenant_id IS NULL, config_value FROM service_configs
		 WHERE config_key = $1 AND (tenant_id IS NULL OR tenant_id = $2)
		 ORDER BY created_at`, key, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("settings: load %s: %w", key, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var isPlatform bool
		var raw string
		if err := rows.Scan(&isPlatform, &raw); err != nil {
			return nil, nil, fmt.Errorf("settings: load %s: %w", key, err)
		}
		fields := Fields{}
		if strings.TrimSpace(raw) != "" {
			if err := json.Unmarshal([]byte(raw), &fields); err != nil {
				return nil, nil, fmt.Errorf("settings: %s is not a JSON object: %w", key, err)
			}
		}
		if isPlatform {
			platform = fields
		} else {
			tenant = fields
		}
	}
	return platform, tenant, rows.Err()
}

// Save creates or replaces one row.
func (s SQLStore) Save(ctx context.Context, key, description string, tenantID uuid.UUID, fields Fields) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if tenantID != Platform {
		_, err = s.DB.ExecContext(ctx,
			`INSERT INTO service_configs (id, tenant_id, config_key, config_value, config_type, description, is_secret, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 'json', $5, false, now(), now())
			 ON CONFLICT (tenant_id, config_key) DO UPDATE SET config_value = EXCLUDED.config_value, config_type = 'json', updated_at = now()`,
			uuid.New(), tenantID, key, string(raw), description)
		return wrapSave(key, err)
	}
	// The unique index does not cover the platform's row, because Postgres treats two NULL
	// tenants as different. Update first, then insert only when there is still none.
	res, err := s.DB.ExecContext(ctx,
		`UPDATE service_configs SET config_value = $2, config_type = 'json', updated_at = now()
		 WHERE config_key = $1 AND tenant_id IS NULL`, key, string(raw))
	if err != nil {
		return wrapSave(key, err)
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return wrapSave(key, err)
	}
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO service_configs (id, tenant_id, config_key, config_value, config_type, description, is_secret, created_at, updated_at)
		 SELECT $1::uuid, NULL, $2::varchar, $3::text, 'json', $4::varchar, false, now(), now()
		 WHERE NOT EXISTS (SELECT 1 FROM service_configs WHERE config_key = $2::varchar AND tenant_id IS NULL)`,
		uuid.New(), key, string(raw), description)
	return wrapSave(key, err)
}

// Delete removes one row.
func (s SQLStore) Delete(ctx context.Context, key string, tenantID uuid.UUID) error {
	owner := uuid.NullUUID{UUID: tenantID, Valid: tenantID != Platform}
	if _, err := s.DB.ExecContext(ctx,
		`DELETE FROM service_configs WHERE config_key = $1 AND tenant_id IS NOT DISTINCT FROM $2::uuid`, key, owner); err != nil {
		return fmt.Errorf("settings: reset %s: %w", key, err)
	}
	return nil
}

func wrapSave(key string, err error) error {
	if err != nil {
		return fmt.Errorf("settings: save %s: %w", key, err)
	}
	return nil
}
