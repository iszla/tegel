module github.com/iszla/tegel/modules/mcp

go 1.27

require (
	github.com/go-chi/chi/v5 v5.5.0
	github.com/google/jsonschema-go v0.4.3
	github.com/iszla/tegel/core v0.4.0
	github.com/iszla/tegel/modules/auth v0.8.0
	github.com/iszla/tegel/modules/db/sqlite v0.4.1
	github.com/iszla/tegel/modules/migrate v0.4.0
	github.com/iszla/tegel/modules/tenant v0.3.0
	github.com/iszla/tegel/tegeltest v0.2.3
	github.com/modelcontextprotocol/go-sdk v1.9.1
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-chi/cors v1.2.2 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/iszla/tegel/modules/db v0.3.1 // indirect
	github.com/iszla/tegel/modules/session v0.5.0 // indirect
	github.com/lmittmann/tint v1.2.1 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/time v0.15.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0 // indirect
)

replace github.com/iszla/tegel/core => ../../core

replace github.com/iszla/tegel/modules/auth => ../auth

replace github.com/iszla/tegel/modules/db => ../db

replace github.com/iszla/tegel/modules/db/postgres => ../db/postgres

replace github.com/iszla/tegel/modules/db/sqlite => ../db/sqlite

replace github.com/iszla/tegel/modules/migrate => ../migrate

replace github.com/iszla/tegel/modules/session => ../session

replace github.com/iszla/tegel/modules/telemetry => ../telemetry

replace github.com/iszla/tegel/modules/tenant => ../tenant

replace github.com/iszla/tegel/modules/openapi => ../openapi

replace github.com/iszla/tegel/modules/audit => ../audit

replace github.com/iszla/tegel/modules/keyring => ../keyring

replace github.com/iszla/tegel/modules/httpclient => ../httpclient

replace github.com/iszla/tegel/tegeltest => ../../tegeltest

replace github.com/iszla/tegel/tegeltest/containers => ../../tegeltest/containers
