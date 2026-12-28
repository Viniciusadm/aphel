module aphel

go 1.27

require (
	github.com/go-sql-driver/mysql v1.11.0
	github.com/google/uuid v1.6.0
	github.com/mitsuhiko/minijinja/minijinja-go/v3 v3.1.0
	github.com/oapi-codegen/nullable v1.2.0
	github.com/oapi-codegen/runtime v1.10.1
	github.com/tetratelabs/wazero v1.12.0
	golang.org/x/crypto v0.62.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/apapsch/go-jsonmerge/v2 v2.0.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace github.com/mitsuhiko/minijinja/minijinja-go/v3 => ./third_party/minijinja
