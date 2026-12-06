package core

import (
	"errors"
	"fmt"
	"time"

	"github.com/iszla/tegel/core/config"
	"github.com/iszla/tegel/core/middleware"
)

// AppConfig is the "app" config section.
type AppConfig struct {
	// Name identifies the service in logs and /info. Defaults to the binary name.
	Name string `config:"name"`
}

// ServerConfig is the "server" config section for the main HTTP server.
type ServerConfig struct {
	Addr              string        `config:"addr"`
	ReadHeaderTimeout time.Duration `config:"read_header_timeout"`
	ReadTimeout       time.Duration `config:"read_timeout"`
	WriteTimeout      time.Duration `config:"write_timeout"`
	IdleTimeout       time.Duration `config:"idle_timeout"`
	// ShutdownTimeout bounds the graceful server drain (then servers are
	// closed) and, separately, the module stop hooks.
	ShutdownTimeout time.Duration `config:"shutdown_timeout"`
	// DrainDelay keeps serving after readiness turns down at shutdown, so load
	// balancers stop sending traffic before connections close.
	DrainDelay time.Duration `config:"drain_delay"`
	// MaxBodyBytes limits request bodies; 0 disables the limit.
	MaxBodyBytes int64 `config:"max_body_bytes"`
	// HSTSMaxAge enables Strict-Transport-Security when > 0.
	HSTSMaxAge time.Duration `config:"hsts_max_age"`
	// TrustedProxies (IPs or CIDRs, e.g. the Caddy container's network)
	// may set X-Forwarded-For; requests from them get the client's address
	// as RemoteAddr.
	TrustedProxies []string              `config:"trusted_proxies"`
	CORS           middleware.CORSConfig `config:"cors"`
	TLS            TLSConfig             `config:"tls"`
}

// TLSConfig enables TLS on the main server when both files are set. Usually a
// reverse proxy (Caddy) terminates TLS instead.
type TLSConfig struct {
	CertFile string `config:"cert_file"`
	KeyFile  string `config:"key_file"`
}

// Validate requires both TLS files or neither.
func (c ServerConfig) Validate() error {
	var errs []error
	if (c.TLS.CertFile == "") != (c.TLS.KeyFile == "") {
		errs = append(errs, errors.New("tls.cert_file and tls.key_file must be set together"))
	}
	if _, err := middleware.ClientIP(c.TrustedProxies); err != nil {
		errs = append(errs, fmt.Errorf("trusted_proxies: %w", err))
	}
	return errors.Join(errs...)
}

func defaultServerConfig() ServerConfig {
	return ServerConfig{
		Addr:              ":8080",
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ShutdownTimeout:   30 * time.Second,
		MaxBodyBytes:      4 << 20,
		CORS:              middleware.DefaultCORSConfig(),
	}
}

// ManagementConfig is the "management" config section: health, info,
// loggers, pprof and module endpoints such as metrics.
type ManagementConfig struct {
	Enabled bool `config:"enabled"`
	// Addr is the internal management listener, loopback by default: it
	// can change log levels. In a container, set it to ":9090" so probes
	// and scrapers on the container network reach it, and don't publish it.
	// Empty serves management endpoints on the main server under BasePath.
	Addr     string `config:"addr"`
	BasePath string `config:"base_path"`
	// Pprof serves /debug/pprof/ (off by default).
	Pprof bool `config:"pprof"`
}

// Validate checks the base path, which is routed on the main server.
func (c ManagementConfig) Validate() error {
	if err := config.CheckPath("base_path", c.BasePath); err != nil {
		return err
	}
	if c.BasePath == "/" {
		return errors.New(`base_path "/" would hide the app's own routes`)
	}
	return nil
}

func defaultManagementConfig() ManagementConfig {
	return ManagementConfig{Enabled: true, Addr: "127.0.0.1:9090", BasePath: "/manage"}
}
