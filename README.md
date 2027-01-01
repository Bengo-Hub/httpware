# Shared HTTP Middleware (httpware)

**Repository:** `github.com/Bengo-Hub/httpware`

Standardized HTTP middleware for Codevertex microservices, eliminating code duplication across services.

## Features

- **RequestID** - request ID propagation for tracing (a malformed incoming ID is replaced)
- **Tenant / TenantV2** - tenant resolution from JWT claims, headers and the URL; `TenantV2` refuses a
  header or URL that names a different tenant than the caller's token
- **Logging** - structured request logging (path only, never the query string)
- **Recover** - panic recovery with a stack trace; passes `http.ErrAbortHandler` on and never writes
  a second response
- **CORS / StandardCORS** - the one browser cross-origin policy for every service
- **RequireServiceKey / ValidServiceKey** - constant-time, fail-closed service-to-service key check
- **StaticMedia, MediaSigner, IsStreaming / BypassForStreaming** - media serving and streaming helpers
- Sub-packages: `contact`, `money`, `tax`, `pii`, `objectstore`, `tenantexport`, `recap`, `settings`,
  `personname` (the one way every service addresses a person: a real first name, else a polite fallback)

## Installation

Always take the latest tag (`git tag --sort=-v:refname | head -1`); a service pinned to an old tag
misses security fixes.

```bash
go get github.com/Bengo-Hub/httpware@v0.18.0
```

## Usage

### With Chi Router

```go
import (
    "github.com/go-chi/chi/v5"
    httpware "github.com/Bengo-Hub/httpware"
    "go.uber.org/zap"
)

func main() {
    logger, _ := zap.NewProduction()

    r := chi.NewRouter()

    // Add middleware in recommended order
    r.Use(httpware.RequestID)
    r.Use(httpware.Tenant)
    r.Use(httpware.Recover(logger))
    r.Use(httpware.Logging(logger))

    // Your routes here
    r.Get("/health", healthHandler)
}
```

### With Standard net/http

```go
import (
    "net/http"
    httpware "github.com/Bengo-Hub/httpware"
    "go.uber.org/zap"
)

func main() {
    logger, _ := zap.NewProduction()

    handler := http.HandlerFunc(myHandler)

    // Chain middleware
    wrapped := httpware.RequestID(
        httpware.Tenant(
            httpware.Recover(logger)(
                httpware.Logging(logger)(handler),
            ),
        ),
    )

    http.ListenAndServe(":8080", wrapped)
}
```

### Accessing Context Values

```go
func myHandler(w http.ResponseWriter, r *http.Request) {
    requestID := httpware.GetRequestID(r.Context())
    tenantID := httpware.GetTenantID(r.Context())
    userID := httpware.GetUserID(r.Context())

    // Use in logs, database queries, etc.
}
```

### Setting Context Values

```go
// Useful in tests or when propagating context
ctx := httpware.WithRequestID(ctx, "req-123")
ctx = httpware.WithTenantID(ctx, "tenant-456")
ctx = httpware.WithUserID(ctx, "user-789")
```

### CORS Configuration

Every service uses `StandardCORS` with its own origins; do not hand-roll another list.

```go
// origins come from the service's own config (exact origins or "https://*.example.com").
r.Use(httpware.CORS(httpware.StandardCORS(cfg.HTTP.AllowedOrigins)))

// Headers only this service's clients send (a device key, a widget mode) are added, not copied:
r.Use(httpware.CORS(httpware.StandardCORS(origins, "X-Device-Key")))
```

- Every response carries `Vary: Origin`. A request without an `Origin` header passes straight through.
- A preflight from an origin that is not allowed is answered 403 with no CORS headers; an allowed one
  gets 204 with the methods, headers and `Max-Age`.
- The `*` origin answers `Access-Control-Allow-Origin: *` and never sends credentials.

### Service-to-service key

```go
s2s := r.With(httpware.RequireServiceKey(cfg.Auth.APIKey))
s2s.Get("/api/v1/s2s/tenant-export", exportHandler)

// Attach a service principal to the request once the key matched:
httpware.RequireServiceKey(key, httpware.OnServiceAuthorized(func(r *http.Request) *http.Request {
    return r.WithContext(withInternalCaller(r.Context()))
}))
```

The comparison is constant time, and an empty configured key refuses every request (401) instead of
accepting every request. `ValidServiceKey(r, key)` is the same check for code that cannot use
middleware.

### StaticMedia (v0.6.0)

Serves `/media/*` uploads so they cache close to the user (browser, service worker, Cloudflare):

```go
r.Handle("/media/*", http.StripPrefix("/media", httpware.StaticMedia(mediaRoot, httpware.MediaOptions{})))
```

- Fingerprinted names (UUID or long hex hash, e.g. `{uuid}_{unix}.png`) get
  `Cache-Control: public, max-age=31536000, immutable`; other names get 1 day plus
  `stale-while-revalidate=604800`. Strong ETag, so revalidation is a 304.
- No directory listings, no dotfiles, no path escape (404).
- `Access-Control-Allow-Origin: *` and `Cross-Origin-Resource-Policy: cross-origin` so service
  workers on the UI origins can store the images; `nosniff`; a sandbox CSP for SVG/HTML/XML.

Upload handlers must keep writing new, unique file names on every upload (never overwrite a
file in place), otherwise an immutable URL would serve stale bytes for a year.

### Streaming helpers (v0.6.0)

- `BypassForStreaming(mw)`: skip a middleware for WebSocket and SSE requests. Wrap chi's
  `Compress` and `Timeout` with it (both break long-lived connections). Replaces the per-service
  `bypassForWebsocket` copies.
- `StreamHeaders(w)`: SSE headers including `X-Accel-Buffering: no` (nginx buffers otherwise).
- `ExtendWriteDeadline(w)`: lift the server `WriteTimeout` for one streaming response.

### Contact details: `pii` and `contact` (v0.7.0)

Two small packages so every service treats phone numbers and email addresses the same way.

`github.com/Bengo-Hub/httpware/contact`
- `NormalizePhone(raw, region)`: E.164 for any country. A number with its country code
  (`+44 7911 123456`, `+256 772 123456`) is checked against that country's rules; `region` (ISO
  code, default `KE`) only decides how a local form such as `0712 345 678` is read, so pass the
  tenant's or contact's country when known. Invalid numbers are rejected. `ValidPhone` wraps it.
- `SubscriberDigits(phone)`: last nine digits, the platform's dedup key for one number.
- `NormalizeEmail(raw)` / `ValidEmailSyntax(raw)`: one lowercased, well formed address with a
  dotted domain. No DNS lookup; senders that need MX checks do them themselves.

`github.com/Bengo-Hub/httpware/pii`
- `MaskEmail`, `MaskPhone`, `MaskString`, `Mask` (picks the right one) for logs and list views.
- `HashAddress(address)`: SHA-256 of the normalised address, used as a lookup key (suppression
  lists, retention) so the address itself need not be stored.
- zap fields `pii.Email`, `pii.Phone`, `pii.Address` log the masked form.

Only services that import `contact` pull in `nyaruka/phonenumbers`.

### Inherited settings: `settings` (use v0.29.2 or later)

A setting that a company inherits from the platform and may customise. Describe it once and use the
same three calls everywhere:

```go
var leavePolicy = settings.Spec[LeavePolicy]{
	Key: "hr.leave_policy", Description: "Leave rules", Default: DefaultLeavePolicy, Validate: LeavePolicy.validate,
}

store := settings.SQLStore{DB: db}                       // the service_configs table
rec, err := leavePolicy.Effective(ctx, store, tenantID)  // rec.Value, rec.Sources, rec.Customised
rec, err = leavePolicy.Customise(ctx, store, tenantID, body) // body: only the fields to change
rec, err = leavePolicy.Reset(ctx, store, tenantID)
```

- Layers: the default in code, the platform's row, the company's row. `settings.Platform` as the tenant
  reads or changes the platform's row. It is a marker of its own and not `uuid.Nil`: a change for
  `uuid.Nil` is refused with `ErrNoTenant`, a read for it gives what every company inherits.
- A row stores only the fields that differ from the layer below, so a company keeps following the
  platform for what it never touched. Never copy defaults into a row, and never seed them.
- `errors.Is(err, settings.ErrInvalid)` is a 400.
- A service without a `service_configs` table, or with an Ent client only, implements `settings.Store`
  (three methods). erp-api does so over `app_settings`.
- Database test: `SETTINGS_TEST_POSTGRES_URL` (uses a temporary table only).

### Object storage: `objectstore` (v0.8.0)

`github.com/Bengo-Hub/httpware/objectstore` is the one place every service stores files (media,
documents, exports, backups), on Cloudflare R2 or any S3 compatible store. No SDK: requests are
signed with SigV4 on net/http (checked byte for byte against the AWS SDK signer).

Configuration, the same in every namespace (one Kubernetes Secret, `object-storage`):

| Env | Meaning |
|---|---|
| `OBJECT_STORAGE_ENDPOINT` | S3 API endpoint, e.g. `https://<account>.r2.cloudflarestorage.com` |
| `OBJECT_STORAGE_ACCESS_KEY_ID`, `OBJECT_STORAGE_SECRET_ACCESS_KEY` | credentials |
| `OBJECT_STORAGE_PUBLIC_BUCKET`, `OBJECT_STORAGE_PRIVATE_BUCKET` | the two buckets |
| `OBJECT_STORAGE_PUBLIC_BASE_URL` | domain serving the public bucket (Cloudflare cached) |
| `OBJECT_STORAGE_REGION` | signing region, default `auto` (R2) |
| `OBJECT_STORAGE_PRESIGN_TTL` | private link lifetime, default `15m` |
| `OBJECT_STORAGE_AUTO_CREATE_BUCKETS` | create missing buckets (local S3 only) |
| `MEDIA_ROOT`, `MEDIA_URL_BASE` | local fallback when no endpoint is set (development) |

Keys are `<service>/<tenant_id>/<media_type>/<yyyy>/<mm>/<uuid>.<ext>`, or
`<service>/users/<user_id>/<media_type>/...` for personal media such as avatars. The media type
(`avatars`, `logos`, `item-images`, `menu-images`, `covers`, `images`, `attachments`, `documents`,
`kyc`, `patient-photos`, `signatures`, `exports`, `backups`, `ebooks`; `Register` adds more)
decides the bucket, the size limit, the accepted types, whether images are re-encoded (EXIF and
trailing bytes removed; since v0.20.0 downscaled and stored as WebP) and the malware scan policy
(see "Upload safety" below).

Videos go through one transcode too (v0.27.0, `video.go`), so a phone clip, a WhatsApp video
and a generated draft are stored the same way: H.264 High, yuv420p, AAC, at most 1920 px on the
long edge (orientation kept), at most 30 fps, fast start, and every metadata tag removed (GPS,
device, creation time). The original is kept when the transcode is not smaller. It needs ffmpeg
(`FFMPEG_PATH` or on PATH); without it the file is stored as it is.

```go
res, err := store.PutVideoFile(ctx, key, "/tmp/upload.mov", objectstore.DefaultVideoProfile)
// or, to work on the file before storing it:
res, err = objectstore.OptimiseVideo(ctx, "", src, dst, objectstore.VideoProfile{MaxSide: 1080})
// errors.Is(err, objectstore.ErrNoFFmpeg) means: store the original
```

```go
store, _ := objectstore.New("inventory", objectstore.FromEnv())
up, err := objectstore.ReadUpload(w, r, "file", objectstore.TypeItemImages) // 400 when IsUploadError
key, _ := store.NewKey(objectstore.Owner{TenantID: tenantID}, objectstore.TypeItemImages, up.Ext)
_ = store.Put(ctx, key, up.Data, up.ContentType)
// save key; on read:
item.ImageURL = store.URL(item.ImageKey) // public URL, or a signed link for private types
```

- Store the key, never a link. `URL` gives the public URL (cached for a year: keys never change
  content) or a presigned link; full `http(s)` URLs pass through.
- `URL` returns values it does not understand (an icon name in the same field) unchanged.
- `Normalize(ref)`: call it before saving a file field a client sends back. A public URL or
  presigned link of the store becomes its key, a full media URL of the service (`MEDIA_URL_BASE`,
  or other old bases given with `WithLegacyBaseURL`) becomes its key or `/media/<rel>` path,
  anything else is kept. `URL`, `Get`, `Exists` and `Delete` accept all of these forms.
- `Owned(ref)`: true only for this service's own keys. Check it before deleting a record's file;
  old volume files and external URLs may be shared and are left alone.
- `Check(ctx)` is a readiness probe: both buckets reachable with the credentials.
- `Open(ctx, ref)` (v0.12.0) streams a stored file (reader, size, content type) without holding it
  in memory.
- `Serve(w, r, ref, contentType)` (v0.13.0) writes a stored file to the response with range
  support, so in-browser PDF, EPUB and audio readers can seek: the reader's Range header goes to
  the bucket and a 206 comes back as is; local files use `http.ServeContent`. It returns
  `ErrNotFound` before writing anything. Use it to serve private files (e-books, documents)
  through the API after the access check.
- `PutStream(ctx, key, r, size, contentType)` (v0.14.0) uploads without holding the file in
  memory (backup archives, large exports): one PUT signed with `UNSIGNED-PAYLOAD`.

#### Direct uploads, ranged reads and video (v0.17.0)

Large files (MarketFlow's video ads) go straight from the browser to the bucket, never through the
API, the ingress or Cloudflare's 100 MB request limit. These need object storage; in local mode
they return `ErrRemoteOnly` and the service takes the file itself (`ReadUpload`, `PutStream`).

| Call | Purpose |
|---|---|
| `UploadURL(ctx, key, contentType, ttl)` | presigned PUT (`DirectUpload{URL, Method, Headers, ExpiresAt}`). The client must send exactly `Headers` (Content-Type and Cache-Control are signed). Mint the key with `NewKey` first |
| `CreateMultipart(ctx, key, contentType)` / `PartURL(key, uploadID, part, ttl)` / `CompleteMultipart(ctx, key, uploadID, parts)` / `AbortMultipart(ctx, key, uploadID)` | presigned multipart upload for files above about 100 MB (parts of 5 MB or more, up to `MaxParts`), resumable per part. The client reports each part's `ETag`, so the bucket's CORS rules must expose `ETag`. Abort uploads given up on: their parts stay in the bucket until then |
| `VerifyUpload(ctx, key)` | after the client reports completion: checks the file exists, fits the media type's `MaxBytes`, and has an allowed type by its first bytes (the declared type is not trusted). A file that breaks a rule is deleted and an upload error returned (400) |
| `OpenRange(ctx, ref, offset, length)` | ranged read, so a worker streams a stored video to YouTube or TikTok in chunks without buffering it; `ErrInvalidRange` past the end |
| `Stat(ctx, ref)` | size and stored content type (`ObjectInfo`) |
| `TypeVideoDrafts` (`video-drafts`) | generated preview videos: public bucket, MP4, up to 300 MB, cached for 5 minutes (`MediaType.CacheControl`) since drafts are deleted after review |
| `TypeVideoSources` (`video-sources`) | customer footage: private bucket, MP4 or MOV, up to 1 GB |

A media type may set `CacheControl` to replace the year-long caching of public objects; it applies
to `Put`, `PutStream` and direct uploads alike. Rules that stay: store the key, never a link;
presigned links are never sent through Image Transformations; deletes go through `Owned` first.

#### Upload safety: malware scan, image compression, PDF and type checks (v0.20.0)

Owner decisions of 12 November 2026. Everything below happens inside `Prepare` (and so
`ReadUpload`), so every service that stores files through them is covered with no code of its own.
Steps, in order: size limit, sniffed type against the allow-list, PDF check, malware scan of the
bytes as uploaded, then the image re-encode.

Malware scan. One clamd for the platform: the ClamAV that already scans mail
(`manifests/email/stalwart-clamav.yaml` in devops-k8s, signatures refreshed by freshclam six
times a day), reached over TCP with clamd's `INSTREAM` command (plain protocol, no dependency).

| Env | Meaning |
|---|---|
| `CLAMD_ADDR` | `host:port` of clamd. Unset inside Kubernetes means `stalwart-clamav.email.svc.cluster.local:3310` (`DefaultClamdAddr`); unset outside Kubernetes (development, unit tests) or `off` turns scanning off |
| `CLAMD_DIAL_TIMEOUT` | connection timeout, Go duration, default `3s` |
| `CLAMD_TIMEOUT` | whole scan timeout, default `60s` |
| `CLAMD_MAX_BYTES` | largest file sent to clamd, default 100 MB (clamd's `StreamMaxLength`) |

| Media type | Scan when clamd answers | clamd unreachable |
|---|---|---|
| `attachments`, `documents`, `kyc`, `signatures`, `patient-photos`, `ebooks`, and any private type a service registers | scanned; infected refused (400) | refused: error wrapping `ErrScanUnavailable` (answer 503), ops alert logged |
| `avatars`, `logos`, `item-images`, `menu-images`, `covers`, `images`, and any public type a service registers | scanned; infected refused (400) | stored, `Scan.Status` is `unavailable`, ops alert logged at error level (`alert=clamd_unavailable`) |
| `exports`, `backups`, `video-drafts`, `video-sources` | not scanned (platform generated, or uploaded straight to the bucket) | not scanned |

`MediaType.Scan` sets the policy (`ScanAuto`, the zero value: public fails open, private fails
closed; `ScanFailClosed`, `ScanFailOpen`, `ScanSkip`). The result is on `Upload.Scan`
(`Status` clean, unavailable or skipped; `ScannedAt`; `Engine`, clamd's version line with the
signature database version and date). Record `scanned_at` and the engine with the file's
metadata. Alerts go to `slog.Default()` (stderr) unless `SetScanLogger` is called; `SetScanner`
swaps the scanner (tests, or another engine).

Images. JPEG, PNG and WebP uploads of an `Image` type are decoded, downscaled to the type's
`MaxSide` (photos 2048 px on the longest edge, `logos` and `signatures` 1200 px) and stored as
lossy WebP (quality 82), which also drops EXIF and anything appended. A `signatures` image that
uses transparency stays PNG (`MediaType.KeepTransparentPNG`, always on for that name, so a
service that registers its own `signatures` keeps it); logos keep transparency inside WebP.
`Upload.ContentType` and `Upload.Ext` say what was stored (`image/webp`, `.webp`), so callers
must use them rather than assume the uploaded type. WebP encoding uses `github.com/gen2brain/webp`
(libwebp transpiled to Go, no cgo, so `CGO_ENABLED=0` builds keep working); resizing uses
`golang.org/x/image/draw` (Catmull-Rom).

PDFs are stored as uploaded but refused (400) when they carry `/JavaScript`, `/JS`, `/Launch`,
`/EmbeddedFile` or `/EmbeddedFiles` (an `/OpenAction` or `/AA` that runs a script carries `/JS`;
one that only opens a page is fine). The check reads the object syntax, decodes `#xx` escaped
names and inflates object streams (`/Type /ObjStm`) within fixed bounds (4096 streams, 8 MB per
stream, 64 MB in all); image, font and page content streams are skipped. It applies to every PDF
that goes through `Prepare`, ebooks included.

Allow-lists. `attachments` (10 MB) and `documents` (20 MB) now accept only PDF, JPEG, PNG, WebP,
plain text (CSV sniffs as `text/plain`, stored as `.txt`), Word (`.docx`) and Excel (`.xlsx`).
HTML, SVG, executables and other zips are refused. Office files are told apart from other zips by
their part names, which a direct upload's first bytes do not show, so `VerifyUpload` refuses Office
files for these two types: send them through the API. Image media types also accept WebP now.

### Tenant exports (`tenantexport`, v0.14.0)

`tenantexport.Write(ctx, db, tenantID, w, opts)` streams one tenant's rows of the service's
database (every table of `current_schema()` with a `tenant_id` column) as gzipped JSON Lines:
an `export` line, one `row` line per row, then a `summary` line with counts. Rows are read one at a
time, so memory stays flat. Columns whose names look like secrets (`DefaultSecretColumns`:
password, secret, token, api key, credential, private key, pin, otp, encrypted) and the
infrastructure tables (outbox, processed events, backups, `*_bk_*` copies) are never exported.

`tenantexport.Handler(db, opts)` serves it for auth-api's tenant backups (v0.14.1: `IsStreaming` also matches `Accept: application/x-ndjson`, which auth-api sends, so routers that wrap Timeout and Compress in `BypassForStreaming` skip both). Mount it as
`GET /api/v1/s2s/tenant-export` and set `Options.InternalKey` so the handler checks `X-API-Key` itself (since v0.16.0 it answers 503 when no key is set, unless `Options.AllowUnauthenticated` is true for a route already behind `RequireServiceKey`), and mount it outside any
request-timeout middleware; the tenant comes from `X-Tenant-ID`. A stream without its summary
line is incomplete.

`tenantexport.Probe(ctx, db, tenantID, opts)` (v0.15.0) reports which tenant tables hold at least one
row, with one indexed `EXISTS` per table, and `Handler` answers `GET ...?probe=1` with that as small
JSON (`has_data`, `tables_with_data`). auth-api probes each covered service first and skips the ones
where the tenant has no rows. A service on an older version answers the probe with the export stream,
which the caller detects from the content type, so bumping is optional but saves a full export.
- Mount `store.MediaHandler()` at `/media` in every service. It serves the media volume (new files
  in local mode, and old `/media/<rel>` paths not yet relinked; private ones, named by
  `WithLegacyPrivate`, only with a link signed by `WithLocalSigner`). With object storage a public
  key redirects (301) to its R2 URL and a private key answers 404.

Moving existing media (v0.10.0). Old values (`/media/<rel>` or `<MEDIA_URL_BASE>/media/<rel>`) keep
working from the volume until each row is relinked:

```go
rl := store.NewRelinker()
key, changed, err := rl.Relink(ctx, brand.LogoURL, objectstore.Owner{TenantID: brand.TenantID.String()}, objectstore.TypeLogos)
// changed: save key on the row. errors.Is(err, objectstore.ErrNotFound): the file is gone, report it.
```

Each referenced file is uploaded under its owner with a content hash name, so one file used by many
rows is stored once and a rerun uploads nothing twice. Files no row references are never moved and
go away with the volume, which is released once every row is relinked.

### Money rounding: `money` (v0.11.0)

The single place services round amounts, so ledgers, balance sheets, tax submissions and FX
conversions agree to the cent. Do not write a private `round2` in a service.

```go
import "github.com/Bengo-Hub/httpware/money"

money.Round2(74.24000000000001)         // 74.24
money.Round(v, money.Places("UGX"))     // currency aware, UGX/RWF/JPY have 0 places
money.Convert(100, rate, "UGX")         // converts and rounds at the target currency places
money.Fields2(&tax, &total)             // round fields in place before sending to a regulator
money.Sum(2, a, b, c)                   // total rounded once
money.Split(100, 2, 3)                  // [33.34 33.33 33.33], parts add back to the total
money.Split(discount, 2, n, weights...) // prorate a discount without losing a cent
```

Rounding is half away from zero and strips float noise (1.005 gives 1.01, negatives mirror).
The currency table mirrors `CURRENCY_META` in shared-ui-lib; keep the two in step.

### VAT: `tax` (v0.19.0)

The single place services work out VAT. Treasury owns the codes and rates; this package owns the
arithmetic, so a till, a storefront cart, an invoice and an eTIMS payload give the same figures. Do not
write a private VAT split, discount proration or band map in a service.

```go
import "github.com/Bengo-Hub/httpware/tax"

res := tax.Compute(tax.Document{
	Lines: []tax.Line{
		{Quantity: 2, UnitPrice: 250, Rate: 16, Inclusive: true, Band: "B"},
		{Quantity: 1, UnitPrice: 300, Rate: 0, Inclusive: true, Band: "D"},
	},
	Discount:     100,                  // resolve a percentage first with tax.PercentOf
	DiscountBase: tax.DiscountOnGross,  // off the bill; tax.DiscountOnNet for an invoice subtotal
})
res.Lines[0].Net, res.Lines[0].Tax  // 377.16, 60.34 after its 62.50 share of the discount
res.Bands[tax.BandStandard]         // the eTIMS header figures for band B

tax.Split(116, 16, true)            // 100, 16, 116
tax.BandFor("D", 0)                 // D; a taxed rate decides B or E, a zero rate trusts A, C or D
```

Rules the package applies:

- VAT is rounded to 2 decimal places on each line, which is how KRA eTIMS validates an item. Totals
  and band figures are sums of the rounded lines.
- A document discount reduces each line before its VAT, because VAT is due on the consideration
  actually paid. The shares add up to the discount exactly.
- Bands follow the OSCU code list: A exempt, B standard, C zero-rated, D non-VAT, E reduced.

`tax/testdata/vectors.json` is shared with `@bengo-hub/shared-ui-lib/tax`; change both together.

### Outbound fetch guard: `netguard` (v0.23.0)

For any request to a URL that came from data (a tenant's website, an uploaded media link, a
provider result). Only public unicast addresses are reached. The check runs in the dialer on the
address actually connected to, after DNS, so DNS rebinding cannot reach the cluster or the cloud
metadata address. Every redirect is checked again.

```go
import "github.com/Bengo-Hub/httpware/netguard"

// https only, port 443, at most 5 redirects (the zero Options).
client := netguard.Client(netguard.Options{Timeout: 10 * time.Second})

// Public pages and media that may lack https: also http on port 80.
media := netguard.Client(netguard.Options{Timeout: 3 * time.Minute, AllowHTTP: true})

// Refuse a bad URL before any request (scheme, credentials, port, non-public IP literal).
if _, err := (netguard.Options{AllowHTTP: true}).CheckURL(ctx, raw); err != nil { ... }

netguard.IsPublic(addr)   // netip.Addr
netguard.IsPublicIP(ip)   // net.IP
```

- The client ignores proxy environment variables, so the dial check always sees the real target.
- `AllowPrivate` turns the address and port checks off; use it only in tests that serve from 127.0.0.1.
- Used by marketflow-api (`internal/platform/publicweb`) and marketflow-ai (`internal/guardrail`).

### Year in review: `recap` (v0.28.0, Resolve and labels v0.28.2)

One contract for every service's year recap. Each service computes its own recap from its own
data when asked (SQL aggregates over existing indexes), keeps it in Redis for the refresh cooldown
(a finished year for a day) and serves it in this shape. No snapshot table and no daily job.
shared-ui-lib's `./recap` viewer shows any of them, and marketflow-api merges them into one
business year and sends customer recaps.

```go
import "github.com/Bengo-Hub/httpware/recap"

// Built-in defaults, then RECAP_DEFAULTS env JSON, then the platform service_configs row
// (recap.ConfigKey, no tenant), then the tenant's row. The service implements only
// recap.OverrideStore over its own service_configs table; a bad layer is logged and skipped.
s := recap.Resolve(ctx, store, tenantID, log)
w := s.Window(year, time.Now())              // From, To (exclusive), CoveredTo, Final
prevFrom, prevTo := s.SameSpanLastYear(w)     // honest growth: same days last year

r, err := recap.NewBuilder(recap.ScopeBusiness, "", "pos", w, s).
    Stat("revenue", total, "KES").
    Growth("growth_revenue", total, lastYear, "KES").
    Peak("best_day", "14 Feb", best, "KES").
    Top("top_items", "", items).
    Build(time.Now())                         // ErrNoActivity when nothing to show
```

- Numbers come from SQL; titles and captions come from fixed English and Swahili copy
  (`RegisterCopy` for a service's own keys), never from a model. Peaks are named with
  `MonthLabel`, `WeekdayLabel`, `HourLabel` and `DateLabel` (v0.28.1), so every service says them alike.
- A service with no service_configs table (maskani) uses `PlatformDefaults` and `Apply`/`ApplyMap`
  over its own tenant settings instead of `Resolve`.
- Zero and empty cards are dropped, a growth card needs a real comparison, and a personal scope
  (customer, guest, host, giver, resident) refuses any item marked `Person`.
- `Require(activity, min)` keeps customers under `min_customer_visits` out.
- `Open`, `LauncherYear`, `NeedsCompute` and `RefreshAllowed` drive viewing, the in-app banner,
  the daily job and the refresh cooldown. `Backoff.Retry` spaces job retries (exponential, jitter,
  cap, max attempts, `Permanent` stops at once); S2S calls keep shared-service-client's retries.

## Middleware Details

### RequestID

- Keeps `X-Request-ID` when it is short and made of letters, digits and `-_.:`; otherwise generates a UUID
- Adds the request ID to response headers
- Stores in context for downstream use

### Tenant

- Extracts `X-Tenant-ID` header and stores it in context. It trusts the header, so use it only where
  authentication and a tenant check run afterwards; `TenantV2` is the safer form.

### TenantV2

Resolves the tenant from JWT claims, then `X-Tenant-ID` / `X-Tenant-Slug`, then the URL parameter.
When the caller has claims and is not a platform owner, a header or URL value that names a different
tenant than the claims is refused with 403 (JSON). Platform owners may scope a request to any tenant
through the URL, and requests without claims (service calls, public routes) keep the header and URL
values. `TenantConfig.AllowMismatch` turns the check off for a service migrating in steps.

To roll the check out on a service whose handlers read the header themselves (v0.18.0): set
`ReportOnly: true` and an `OnMismatch(r, source, supplied, claimed)` that logs. Mismatched requests
go through and are logged; once the logs show no legitimate client sending another tenant, drop
`ReportOnly` to enforce. `OnMismatch` is also called for enforced refusals.

### Logging

Logs each request with:
- HTTP method and path
- Response status code
- Request duration
- Request ID
- Tenant ID (if present)

### Recover

- Catches panics in handlers
- Logs error with stack trace and request ID
- Returns HTTP 500 unless the response had already started (no second write)
- Re-panics `http.ErrAbortHandler` so a deliberate abort reaches the server

## Migration from Local Middleware

Replace local middleware imports:

```go
// Before
import "your-service/internal/shared/middleware"

// After
import httpware "github.com/Bengo-Hub/httpware"
```

Update usage:
```go
// Before
r.Use(middleware.RequestID)
r.Use(middleware.Tenant)
r.Use(middleware.Logging(logger))
r.Use(middleware.Recover(logger))

// After
r.Use(httpware.RequestID)
r.Use(httpware.Tenant)
r.Use(httpware.Logging(logger))
r.Use(httpware.Recover(logger))
```

Then remove `internal/shared/middleware/` directory.

## Header Constants

| Header | Constant | Purpose |
|--------|----------|---------|
| `X-Request-ID` | `HeaderRequestID` | Distributed tracing |
| `X-Tenant-ID` | `HeaderTenantID` | Multi-tenant isolation |
| `X-Tenant-Slug` | `HeaderTenantSlug` | Tenant slug (checked against the token by `TenantV2`) |
| `X-Outlet-ID` | `HeaderOutletID` | Active outlet or branch |
| `X-API-Key` | `HeaderAPIKey` | Shared service-to-service key |

## Context Keys

| Key | Type | Purpose |
|-----|------|---------|
| `RequestIDKey` | `contextKey` | Request tracing |
| `TenantIDKey` | `contextKey` | Tenant isolation |
| `UserIDKey` | `contextKey` | User identification |
| `TenantSlugKey` | `contextKey` | Tenant slug |
| `OutletIDKey` | `contextKey` | Resolved outlet |
| `IsPlatformOwnerKey` | `contextKey` | Platform owner flag |

## Services Using This Library

pos-api, treasury-api, inventory-api, ordering-backend, logistics-api, erp-api, marketflow-api,
notifications-api, subscriptions-api, auth-api, hospital-api, library-api, maskani-api, projects-api
and ticketing-api. Keep them on the latest tag; the older ones (below v0.15.0) lack the tenant export
probe, and below v0.16.0 lack `RequireServiceKey`, the fixed CORS and the `TenantV2` mismatch check.
v0.17.0 adds direct uploads and the video media types; the only change to existing calls is that
MP4 and MOV uploads now get a `.mp4` or `.mov` extension and MOV sniffs as `video/quicktime`.
v0.20.0 scans uploads with clamd and stores images as WebP; see the bump steps in `TAGGING.md`
before moving a service to it.
