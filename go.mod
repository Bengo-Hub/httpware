module github.com/Bengo-Hub/httpware

go 1.26.0

require (
	github.com/gen2brain/webp v0.6.4
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.7.1
	github.com/microcosm-cc/bluemonday v1.0.27
	github.com/nyaruka/phonenumbers v1.8.1
	go.uber.org/zap v1.27.0
	golang.org/x/image v0.25.0
	golang.org/x/net v0.26.0
)

require (
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/ebitengine/purego v0.10.1 // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/crypto v0.27.0 // indirect
	golang.org/x/sync v0.12.0 // indirect
	golang.org/x/text v0.23.0 // indirect
	google.golang.org/protobuf v1.36.11 // indirect
)

// v0.27.0 was cut from the stale main branch and lacks netguard, geo and richtext; use v0.27.1.
retract v0.27.0
