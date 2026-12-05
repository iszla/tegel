module github.com/iszla/tegel/modules/httpclient

go 1.27

require (
	github.com/iszla/tegel/core v0.3.0
	github.com/iszla/tegel/tegeltest v0.2.1
	golang.org/x/time v0.16.0
)

require (
	github.com/go-chi/chi/v5 v5.5.0 // indirect
	github.com/go-chi/cors v1.2.2 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/lmittmann/tint v1.2.1 // indirect
	go.yaml.in/yaml/v3 v3.0.3 // indirect
)

replace github.com/iszla/tegel/core => ../../core

replace github.com/iszla/tegel/tegeltest => ../../tegeltest
