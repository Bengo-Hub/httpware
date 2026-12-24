package recap

import (
	"context"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ConfigKey is the service config key that holds a recap override as JSON (the keys of Settings,
// only those that differ). A row without a tenant is the platform default; a tenant's row is
// written only when the tenant customises something, so it inherits every later change to the
// defaults it did not touch.
const ConfigKey = "year_recap"

// OverrideStore reads the stored overrides for a tenant: the platform row and the tenant's row,
// each empty when there is none. Each service implements it over its own service_configs table.
type OverrideStore interface {
	Overrides(ctx context.Context, tenantID uuid.UUID) (platform, tenant string, err error)
}

// Resolve layers a tenant's recap settings: the built-in defaults, then RECAP_DEFAULTS from the
// environment, then the platform row, then the tenant's row. A bad layer is logged and skipped,
// never fatal, so a typo in one override cannot take the recap down. A nil store or logger is
// allowed (defaults only, no logging).
func Resolve(ctx context.Context, store OverrideStore, tenantID uuid.UUID, log *zap.Logger) Settings {
	if log == nil {
		log = zap.NewNop()
	}
	st, err := PlatformDefaults()
	if err != nil {
		log.Warn("RECAP_DEFAULTS ignored", zap.Error(err))
	}
	if store == nil {
		return st
	}
	platform, tenant, err := store.Overrides(ctx, tenantID)
	if err != nil {
		log.Warn("recap overrides not read, using the defaults", zap.String("tenant_id", tenantID.String()), zap.Error(err))
		return st
	}
	for _, layer := range []struct{ name, raw string }{{"platform", platform}, {"tenant", tenant}} {
		next, err := st.Apply([]byte(layer.raw))
		if err != nil {
			log.Warn("recap override ignored", zap.String("layer", layer.name), zap.String("tenant_id", tenantID.String()), zap.Error(err))
			continue
		}
		st = next
	}
	return st
}
