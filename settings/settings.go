// Package settings resolves a typed setting that a company inherits from the platform and may
// customise. A setting is one JSON object. It is built from three layers: the default in code, the
// platform's row, then the company's row. A stored row holds only the fields its owner changed, so
// a company keeps following the platform for every field it never touched.
//
// A service describes a setting once with a Spec and reads, customises or resets it through a
// Store. SQLStore is the store for the service_configs table most services have.
package settings

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/uuid"
)

// Platform is the owner of the platform's own row: pass it as the tenant to read or change what
// every company inherits. It is not uuid.Nil, so a tenant id that got lost on the way never
// changes the platform's row.
var Platform = uuid.Max

var (
	// ErrInvalid wraps a change the setting does not allow. Handlers answer 400.
	ErrInvalid = errors.New("invalid setting")
	// ErrNoTenant refuses a change for uuid.Nil.
	ErrNoTenant = errors.New("settings: a change needs a tenant")
)

// Where a field of a Record came from.
const (
	SourcePlatform = "platform" // inherited: the default in code or the platform's row
	SourceTenant   = "tenant"   // the own row of whoever is asking, also when that is the platform
)

// Fields are the changed fields of a stored row by JSON name.
type Fields map[string]json.RawMessage

// Store keeps the rows. A missing row is empty Fields, not an error.
type Store interface {
	// Load reads the platform's row and the tenant's. For Platform the second one is empty.
	Load(ctx context.Context, key string, tenantID uuid.UUID) (platform, tenant Fields, err error)
	// Save creates or replaces the row of the tenant, or the platform's for Platform.
	Save(ctx context.Context, key, description string, tenantID uuid.UUID, fields Fields) error
	// Delete removes the row. Deleting a missing row is not an error.
	Delete(ctx context.Context, key string, tenantID uuid.UUID) error
}

// Record is a setting as one company sees it.
type Record[T any] struct {
	Value T `json:"value"`
	// Sources says for each JSON field whether it is inherited or the company's own.
	Sources map[string]string `json:"sources"`
	// Customised is true when the company has at least one field of its own.
	Customised bool `json:"customised"`
}

// Spec describes one setting. T is a struct.
type Spec[T any] struct {
	Key         string
	Description string
	Default     func() T
	// Validate checks the whole value after a change. nil accepts everything.
	Validate func(T) error
}

// Effective is the setting for a company, or what every company inherits for Platform.
func (sp Spec[T]) Effective(ctx context.Context, s Store, tenantID uuid.UUID) (Record[T], error) {
	inherited, own, err := load(ctx, s, sp.Key, tenantID)
	if err != nil {
		return Record[T]{}, err
	}
	return Overlay(sp.Default(), inherited, own)
}

// load reads the row the tenant inherits from and its own. The platform inherits from the default
// in code only, so its row is its own.
func load(ctx context.Context, s Store, key string, tenantID uuid.UUID) (inherited, own Fields, err error) {
	platform, tenant, err := s.Load(ctx, key, tenantID)
	if tenantID == Platform {
		return nil, platform, err
	}
	return platform, tenant, err
}

// Customise applies a JSON object with the fields to change and stores only what differs from the
// layers below. A field set back to the inherited value stops being the company's own.
func (sp Spec[T]) Customise(ctx context.Context, s Store, tenantID uuid.UUID, patch []byte) (Record[T], error) {
	if tenantID == uuid.Nil {
		return Record[T]{}, ErrNoTenant
	}
	inherited, own, err := load(ctx, s, sp.Key, tenantID)
	if err != nil {
		return Record[T]{}, err
	}
	cur, err := Overlay(sp.Default(), inherited, own)
	if err != nil {
		return cur, err
	}
	var changes Fields
	if err := json.Unmarshal(patch, &changes); err != nil {
		return cur, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	// A field in the patch replaces the whole field. Decoding straight into the current value
	// would keep old fields of list items the patch leaves out.
	next, err := Overlay(cur.Value, nil, changes)
	if err != nil {
		return cur, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if sp.Validate != nil {
		if err := sp.Validate(next.Value); err != nil {
			return cur, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	base, err := Overlay(sp.Default(), inherited, nil)
	if err != nil {
		return cur, err
	}
	diff, err := Diff(base.Value, next.Value)
	if err != nil {
		return cur, err
	}
	if len(diff) == 0 {
		err = s.Delete(ctx, sp.Key, tenantID)
	} else {
		err = s.Save(ctx, sp.Key, sp.Description, tenantID, diff)
	}
	if err != nil {
		return cur, err
	}
	return Overlay(sp.Default(), inherited, diff)
}

// Reset removes the company's row, so it inherits every field again.
func (sp Spec[T]) Reset(ctx context.Context, s Store, tenantID uuid.UUID) (Record[T], error) {
	if tenantID == uuid.Nil {
		return Record[T]{}, ErrNoTenant
	}
	if err := s.Delete(ctx, sp.Key, tenantID); err != nil {
		return Record[T]{}, err
	}
	return sp.Effective(ctx, s, tenantID)
}

// Overlay lays the platform's fields and then the company's over def and says where each field
// came from. A stored field that T no longer has is ignored.
func Overlay[T any](def T, platform, tenant Fields) (Record[T], error) {
	merged, err := fieldsOf(def)
	if err != nil {
		return Record[T]{}, err
	}
	out := Record[T]{Sources: map[string]string{}}
	for _, name := range fieldNames(reflect.TypeFor[T]()) {
		out.Sources[name] = SourcePlatform
	}
	for _, layer := range []struct {
		fields Fields
		own    bool
	}{{platform, false}, {tenant, true}} {
		for name, value := range layer.fields {
			if _, known := out.Sources[name]; !known {
				continue
			}
			merged[name] = value
			if layer.own {
				out.Sources[name], out.Customised = SourceTenant, true
			}
		}
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return Record[T]{}, err
	}
	if err := json.Unmarshal(raw, &out.Value); err != nil {
		return Record[T]{}, fmt.Errorf("settings: decode: %w", err)
	}
	return out, nil
}

// Diff is what a row stores: the fields of next that are not the same in base. A field that base
// has and next leaves out (omitempty) was emptied, and is stored as null.
func Diff[T any](base, next T) (Fields, error) {
	a, err := fieldsOf(base)
	if err != nil {
		return nil, err
	}
	b, err := fieldsOf(next)
	if err != nil {
		return nil, err
	}
	out := Fields{}
	for name, value := range b {
		if !bytes.Equal(a[name], value) {
			out[name] = value
		}
	}
	for name := range a {
		if _, ok := b[name]; !ok {
			out[name] = json.RawMessage("null")
		}
	}
	return out, nil
}

// fieldNames are the JSON names of a struct's fields. They come from the type, because a value
// leaves out its empty omitempty fields.
func fieldNames(t reflect.Type) []string {
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for _, f := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || (f.Anonymous && name == "") {
			continue
		}
		out = append(out, cmp.Or(name, f.Name))
	}
	return out
}

// fieldsOf reads v as a JSON object.
func fieldsOf(v any) (Fields, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := Fields{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("settings: a setting must be a JSON object: %w", err)
	}
	return out, nil
}
