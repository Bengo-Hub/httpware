package settings

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type step struct {
	Name  string `json:"name"`
	Owner string `json:"owner"`
}

type policy struct {
	Days  int    `json:"days"`
	Alert bool   `json:"alert"`
	Steps []step `json:"steps"`
	// Tills is left out of the JSON while it is empty.
	Tills map[string]int `json:"tills,omitempty"`
}

var spec = Spec[policy]{
	Key:         "test.policy",
	Description: "a policy",
	Default:     func() policy { return policy{Days: 14, Steps: []step{{"Laptop", "IT"}}} },
	Validate: func(p policy) error {
		if p.Days < 1 {
			return errors.New("days must be 1 or more")
		}
		return nil
	},
}

// memory is a Store without a database.
type memory map[string]Fields

func (m memory) at(key string, id uuid.UUID) string { return key + id.String() }

func (m memory) Load(_ context.Context, key string, id uuid.UUID) (Fields, Fields, error) {
	if id == Platform {
		return m[m.at(key, Platform)], nil, nil
	}
	return m[m.at(key, Platform)], m[m.at(key, id)], nil
}

func (m memory) Save(_ context.Context, key, _ string, id uuid.UUID, f Fields) error {
	m[m.at(key, id)] = f
	return nil
}

func (m memory) Delete(_ context.Context, key string, id uuid.UUID) error {
	delete(m, m.at(key, id))
	return nil
}

func TestInMemory(t *testing.T) { inheritAndCustomise(t, memory{}) }

// TestOnPostgres needs SETTINGS_TEST_POSTGRES_URL. It works on a temporary table only.
func TestOnPostgres(t *testing.T) {
	dsn := os.Getenv("SETTINGS_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("SETTINGS_TEST_POSTGRES_URL not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // a temporary table belongs to one connection
	if _, err := db.Exec(`CREATE TEMP TABLE service_configs (
		id uuid PRIMARY KEY, tenant_id uuid, config_key varchar NOT NULL, config_value text NOT NULL,
		config_type varchar NOT NULL DEFAULT 'string', description varchar, is_secret boolean NOT NULL DEFAULT false,
		created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL);
		CREATE UNIQUE INDEX ON pg_temp.service_configs (tenant_id, config_key)`); err != nil {
		t.Fatal(err)
	}
	inheritAndCustomise(t, SQLStore{DB: db})

	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM service_configs WHERE tenant_id IS NULL`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("%d platform rows, %v: want one however often it is changed", rows, err)
	}
	if _, err := db.Exec(`UPDATE service_configs SET config_value = '"text"'`); err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Effective(context.Background(), SQLStore{DB: db}, uuid.New()); err == nil {
		t.Fatal("a row that is no object must be reported, not read as the default")
	}
}

func inheritAndCustomise(t *testing.T, s Store) {
	ctx := context.Background()
	shop, other := uuid.New(), uuid.New()
	must := func(r Record[policy], err error) Record[policy] {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	if r := must(spec.Effective(ctx, s, shop)); r.Customised || r.Value.Days != 14 {
		t.Fatalf("without rows the default applies: %+v", r)
	}
	if r := must(spec.Customise(ctx, s, shop, []byte(`{"alert":true,"unknown":1}`))); !r.Customised || !r.Value.Alert ||
		r.Sources["alert"] != SourceTenant || r.Sources["days"] != SourcePlatform || r.Sources["unknown"] != "" {
		t.Fatalf("one own field: %+v", r)
	}

	// The platform changes twice, the second time a field of a list item is left out.
	if r := must(spec.Customise(ctx, s, Platform, []byte(`{"days":21}`))); !r.Customised || r.Sources["days"] != SourceTenant ||
		r.Sources["alert"] != SourcePlatform || !must(spec.Effective(ctx, s, Platform)).Customised {
		t.Fatalf("the platform sees which defaults it changed: %+v", r)
	}
	must(spec.Customise(ctx, s, Platform, []byte(`{"days":30,"steps":[{"name":"Keys"}]}`)))
	r := must(spec.Effective(ctx, s, shop))
	if r.Value.Days != 30 || !r.Value.Alert || len(r.Value.Steps) != 1 || r.Value.Steps[0] != (step{Name: "Keys"}) {
		t.Fatalf("a company follows the platform for what it never touched: %+v", r.Value)
	}
	if r := must(spec.Effective(ctx, s, other)); r.Customised || r.Value.Days != 30 || r.Value.Alert {
		t.Fatalf("another company: %+v", r)
	}

	for _, bad := range []string{`{"days":0}`, `{"days":"ten"}`, `[1]`, `{`} {
		if _, err := spec.Customise(ctx, s, shop, []byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", bad, err)
		}
	}
	if got := must(spec.Effective(ctx, s, shop)); got.Value.Days != 30 {
		t.Fatalf("a refused change must not be stored: %+v", got.Value)
	}

	// A lost tenant id must never reach the platform's row, which every company inherits.
	if _, err := spec.Customise(ctx, s, uuid.Nil, []byte(`{"days":3}`)); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("a change without a tenant: %v, want ErrNoTenant", err)
	}
	if _, err := spec.Reset(ctx, s, uuid.Nil); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("a reset without a tenant: %v, want ErrNoTenant", err)
	}
	if r := must(spec.Effective(ctx, s, uuid.Nil)); r.Value.Days != 30 || r.Customised {
		t.Fatalf("a read without a tenant gives what every company inherits: %+v", r)
	}

	if r := must(spec.Customise(ctx, s, shop, []byte(`{"alert":false}`))); r.Customised {
		t.Fatalf("a field set back to the inherited value is no longer the company's own: %+v", r)
	}
	must(spec.Customise(ctx, s, shop, []byte(`{"days":7}`)))
	if r := must(spec.Reset(ctx, s, shop)); r.Customised || r.Value.Days != 30 {
		t.Fatalf("after a reset: %+v", r)
	}

	// A field that is empty by default can be set, and emptied again against the platform.
	if r := must(spec.Customise(ctx, s, shop, []byte(`{"tills":{"a":1}}`))); r.Value.Tills["a"] != 1 || r.Sources["tills"] != SourceTenant {
		t.Fatalf("a field the default leaves out: %+v", r)
	}
	must(spec.Customise(ctx, s, Platform, []byte(`{"tills":{"p":2}}`)))
	if r := must(spec.Customise(ctx, s, shop, []byte(`{"tills":{}}`))); len(r.Value.Tills) != 0 || !r.Customised {
		t.Fatalf("emptied by the company: %+v", r)
	}
	if r := must(spec.Effective(ctx, s, shop)); len(r.Value.Tills) != 0 {
		t.Fatalf("stays empty: %+v", r)
	}
	if r := must(spec.Reset(ctx, s, shop)); r.Value.Tills["p"] != 2 {
		t.Fatalf("inherits the platform's tills again: %+v", r)
	}
	if r := must(spec.Reset(ctx, s, Platform)); r.Value.Days != 14 {
		t.Fatalf("the platform's reset brings back the default in code: %+v", r)
	}
	must(spec.Customise(ctx, s, Platform, []byte(`{"days":15}`)))
}
