module github.com/iszla/tegel/modules/auth/oidc

go 1.27

require (
	github.com/coreos/go-oidc/v3 v3.21.0
	github.com/go-chi/chi/v5 v5.5.0
	github.com/go-jose/go-jose/v4 v4.1.9
	github.com/iszla/tegel/core v0.3.0
	github.com/iszla/tegel/modules/auth v0.3.0
	github.com/iszla/tegel/modules/session v0.3.1
	github.com/iszla/tegel/tegeltest v0.2.1
	golang.org/x/oauth2 v0.38.0
)

require (
	github.com/go-chi/cors v1.2.2 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/iszla/tegel/modules/db v0.2.1 // indirect
	github.com/iszla/tegel/modules/tenant v0.1.0 // indirect
	github.com/lmittmann/tint v1.2.1 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
)

replace github.com/iszla/tegel/core => ../../../core

replace github.com/iszla/tegel/modules/auth => ..

replace github.com/iszla/tegel/modules/db => ../../db

replace github.com/iszla/tegel/modules/db/sqlite => ../../db/sqlite

replace github.com/iszla/tegel/modules/db/postgres => ../../db/postgres

replace github.com/iszla/tegel/modules/openapi => ../../openapi

replace github.com/iszla/tegel/modules/session => ../../session

replace github.com/iszla/tegel/tegeltest => ../../../tegeltest

replace github.com/iszla/tegel/tegeltest/containers => ../../../tegeltest/containers

replace github.com/iszla/tegel/modules/tenant => ../../tenant

replace github.com/iszla/tegel/modules/migrate => ../../migrate
