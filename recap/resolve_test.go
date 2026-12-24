package recap

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeStore struct {
	platform, tenant string
	err              error
}

func (f fakeStore) Overrides(context.Context, uuid.UUID) (string, string, error) {
	return f.platform, f.tenant, f.err
}

func TestResolveLayers(t *testing.T) {
	t.Setenv("RECAP_DEFAULTS", `{"top_list_size":7}`)
	id := uuid.New()

	// The tenant row wins over the platform row, which wins over RECAP_DEFAULTS.
	st := Resolve(context.Background(), fakeStore{platform: `{"label":"Wrapped","min_customer_visits":4}`, tenant: `{"min_customer_visits":6}`}, id, nil)
	if st.TopListSize != 7 || st.Label != "Wrapped" || st.MinCustomerVisits != 6 {
		t.Fatalf("layers: %+v", st)
	}

	// A bad layer is skipped and the others still apply.
	st = Resolve(context.Background(), fakeStore{platform: `{"label":`, tenant: `{"min_customer_visits":6}`}, id, nil)
	if st.Label != Defaults().Label || st.MinCustomerVisits != 6 || st.TopListSize != 7 {
		t.Fatalf("bad platform layer: %+v", st)
	}

	// A store error and a nil store fall back to the environment defaults.
	for name, store := range map[string]OverrideStore{"error": fakeStore{err: errors.New("down")}, "nil": nil} {
		if st := Resolve(context.Background(), store, id, nil); st.TopListSize != 7 || st.MinCustomerVisits != Defaults().MinCustomerVisits {
			t.Fatalf("%s store: %+v", name, st)
		}
	}
}
