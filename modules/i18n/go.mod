module github.com/iszla/tegel/modules/i18n

go 1.27

require (
	github.com/go-chi/chi/v5 v5.5.0
	github.com/iszla/tegel/core v0.4.0
	github.com/iszla/tegel/tegeltest v0.2.3
	github.com/nicksnyder/go-i18n/v2 v2.7.0
	go.yaml.in/yaml/v3 v3.0.5
	golang.org/x/text v0.45.0
)

require (
	github.com/go-chi/cors v1.2.2 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/lmittmann/tint v1.2.1 // indirect
)

replace github.com/iszla/tegel/core => ../../core

replace github.com/iszla/tegel/tegeltest => ../../tegeltest
