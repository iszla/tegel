package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/core/config"
)

type TLS struct {
	Cert string `config:"cert"`
	Key  string `config:"key"`
}

type Server struct {
	Addr           string            `config:"addr"`
	ReadTimeout    time.Duration     `config:"read_timeout"`
	MaxBodyBytes   int64             `config:"max_body_bytes"`
	Debug          bool              `config:"debug"`
	AllowedOrigins []string          `config:"allowed_origins"`
	Levels         map[string]string `config:"levels"`
	TLS            TLS               `config:"tls"`
	Password       string            `config:"password"`
}

func defaults() Server {
	return Server{Addr: ":8080", ReadTimeout: 5 * time.Second, MaxBodyBytes: 1024, Levels: map[string]string{}}
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func load(t *testing.T, o config.Options) *config.Config {
	t.Helper()
	c, err := config.Load(o)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}

func bind(t *testing.T, c *config.Config) Server {
	t.Helper()
	s := defaults()
	if err := c.Bind("server", &s); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	return s
}

func entry(t *testing.T, c *config.Config, key string) config.Entry {
	t.Helper()
	for _, e := range c.Explain() {
		if e.Key == key {
			return e
		}
	}
	t.Fatalf("no entry %q in %+v", key, c.Explain())
	return config.Entry{}
}

func TestDefaultsSurviveWhenNothingIsSet(t *testing.T) {
	c := load(t, config.Options{})
	s := bind(t, c)
	if s.Addr != ":8080" || s.ReadTimeout != 5*time.Second {
		t.Fatalf("got %+v", s)
	}
	e := entry(t, c, "server.read_timeout")
	if e.Value != "5s" || e.Source != "default" {
		t.Fatalf("got %+v", e)
	}
}

func TestFileOverridesDefaultsAndLaterFilesWin(t *testing.T) {
	a := writeFile(t, "a.yaml", "server:\n  addr: ':9000'\n  read_timeout: 2s\n  tls:\n    cert: /a.pem\n")
	b := writeFile(t, "b.yaml", "server:\n  addr: ':9001'\n")
	c := load(t, config.Options{Files: []string{a, b}})
	s := bind(t, c)
	if s.Addr != ":9001" || s.ReadTimeout != 2*time.Second || s.TLS.Cert != "/a.pem" || s.MaxBodyBytes != 1024 {
		t.Fatalf("got %+v", s)
	}
	if e := entry(t, c, "server.addr"); e.Source != "file:"+b {
		t.Fatalf("source = %q", e.Source)
	}
	if e := entry(t, c, "server.tls.cert"); e.Source != "file:"+a {
		t.Fatalf("source = %q", e.Source)
	}
}

func TestEnvOverridesFileWithUnderscoreKeysAndTypes(t *testing.T) {
	f := writeFile(t, "c.yaml", "server:\n  addr: ':9000'\n")
	c := load(t, config.Options{Files: []string{f}, EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_SERVER_ADDR=:7000",
		"TEGEL_SERVER_READ_TIMEOUT=250ms",
		"TEGEL_SERVER_MAX_BODY_BYTES=2048",
		"TEGEL_SERVER_DEBUG=true",
		"TEGEL_SERVER_TLS_KEY=/k.pem",
		"TEGEL_SERVER_ALLOWED_ORIGINS=https://a.se,https://b.se",
		"UNRELATED=1",
	}})
	s := bind(t, c)
	if s.Addr != ":7000" || s.ReadTimeout != 250*time.Millisecond || s.MaxBodyBytes != 2048 || !s.Debug || s.TLS.Key != "/k.pem" {
		t.Fatalf("got %+v", s)
	}
	if !slices.Equal(s.AllowedOrigins, []string{"https://a.se", "https://b.se"}) {
		t.Fatalf("origins = %v", s.AllowedOrigins)
	}
	if e := entry(t, c, "server.addr"); e.Source != "env:TEGEL_SERVER_ADDR" {
		t.Fatalf("source = %q", e.Source)
	}
}

func TestEnvFileSuffixReadsSecretFromFile(t *testing.T) {
	pw := writeFile(t, "pw", "s3cret\n")
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_PASSWORD_FILE=" + pw}})
	s := bind(t, c)
	if s.Password != "s3cret" {
		t.Fatalf("password = %q", s.Password)
	}
	e := entry(t, c, "server.password")
	if e.Source != "env:TEGEL_SERVER_PASSWORD_FILE" || e.Value != "******" {
		t.Fatalf("got %+v", e)
	}
}

func TestEnvFileSuffixMissingFileIsAnError(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_PASSWORD_FILE=/does/not/exist"}})
	s := defaults()
	if err := c.Bind("server", &s); err == nil || !strings.Contains(err.Error(), "TEGEL_SERVER_PASSWORD_FILE") {
		t.Fatalf("err = %v", err)
	}
}

func TestMapFieldFromFileAndEnv(t *testing.T) {
	f := writeFile(t, "m.yaml", "server:\n  levels:\n    db: debug\n    http.access: warn\n")
	c := load(t, config.Options{Files: []string{f}})
	if s := bind(t, c); s.Levels["db"] != "debug" || s.Levels["http.access"] != "warn" {
		t.Fatalf("levels = %v", s.Levels)
	}

	c = load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_LEVELS=db=debug,messaging.nats=error"}})
	if s := bind(t, c); s.Levels["db"] != "debug" || s.Levels["messaging.nats"] != "error" {
		t.Fatalf("levels = %v", s.Levels)
	}
}

func TestUnknownKeyIsAnError(t *testing.T) {
	f := writeFile(t, "u.yaml", "server:\n  adr: ':1'\n")
	c := load(t, config.Options{Files: []string{f}})
	s := defaults()
	if err := c.Bind("server", &s); err == nil || !strings.Contains(err.Error(), "adr") {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidValueIsAnError(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_READ_TIMEOUT=soon"}})
	s := defaults()
	if err := c.Bind("server", &s); err == nil || !strings.Contains(err.Error(), "server") {
		t.Fatalf("err = %v", err)
	}
}

type validated struct {
	Port int `config:"port"`
}

func (v validated) Validate() error {
	if v.Port <= 0 {
		return errors.New("port must be positive")
	}
	return nil
}

func TestValidateIsCalled(t *testing.T) {
	c := load(t, config.Options{})
	v := validated{}
	if err := c.Bind("v", &v); err == nil || !strings.Contains(err.Error(), "port must be positive") || !strings.Contains(err.Error(), "v") {
		t.Fatalf("err = %v", err)
	}
}

func TestBindingSameSectionTwiceIsAnError(t *testing.T) {
	c := load(t, config.Options{})
	bind(t, c)
	s := defaults()
	if err := c.Bind("server", &s); err == nil {
		t.Fatal("expected error")
	}
}

func TestUnusedReportsUnboundFileSections(t *testing.T) {
	f := writeFile(t, "x.yaml", "server:\n  addr: ':1'\nfoo:\n  bar: 1\nbaz: 2\n")
	c := load(t, config.Options{Files: []string{f}})
	bind(t, c)
	if got := c.Unused(); !slices.Equal(got, []string{"baz", "foo"}) {
		t.Fatalf("unused = %v", got)
	}
}

func TestMissingFileIsAnErrorButOptionalIsNot(t *testing.T) {
	if _, err := config.Load(config.Options{Files: []string{"/nope.yaml"}}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	if _, err := config.Load(config.Options{OptionalFiles: []string{"/nope.yaml"}}); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidYAMLIsAnError(t *testing.T) {
	f := writeFile(t, "bad.yaml", "server: [unclosed\n")
	if _, err := config.Load(config.Options{Files: []string{f}}); err == nil || !strings.Contains(err.Error(), f) {
		t.Fatalf("err = %v", err)
	}
}

func TestExplainIsSortedAcrossSections(t *testing.T) {
	c := load(t, config.Options{})
	bind(t, c)
	v := validated{Port: 1}
	if err := c.Bind("app", &v); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, e := range c.Explain() {
		keys = append(keys, e.Key)
	}
	if !slices.IsSorted(keys) || keys[0] != "app.port" {
		t.Fatalf("keys = %v", keys)
	}
}

type Pool struct {
	MaxConns int `config:"max_conns"`
}

type Common struct {
	Timeout time.Duration `config:"timeout"`
	Pool    Pool          `config:"pool"`
}

type Driver struct {
	URL string `config:"url"`
	Common
}

func TestEmbeddedStructsAreFlattened(t *testing.T) {
	f := writeFile(t, "e.yaml", "db:\n  url: postgres://x\n  timeout: 3s\n  pool:\n    max_conns: 4\n")
	c := load(t, config.Options{Files: []string{f}, EnvPrefix: "TEGEL", Environ: []string{"TEGEL_DB_POOL_MAX_CONNS=8"}})
	d := Driver{Timeout: time.Second, Pool: Pool{MaxConns: 1}}
	if err := c.Bind("db", &d); err != nil {
		t.Fatal(err)
	}
	if d.URL != "postgres://x" || d.Timeout != 3*time.Second || d.Pool.MaxConns != 8 {
		t.Fatalf("got %+v", d)
	}
	if e := entry(t, c, "db.pool.max_conns"); e.Source != "env:TEGEL_DB_POOL_MAX_CONNS" {
		t.Fatalf("got %+v", e)
	}
}

type dsnConfig struct {
	URL    string `config:"url"`
	Public string `config:"public"`
}

func TestExplainRedactsPasswordsInURLs(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_URL=postgres://app:hunter2@db:5432/app?sslmode=disable",
		"TEGEL_X_PUBLIC=https://example.com/path",
	}})
	var d dsnConfig
	if err := c.Bind("x", &d); err != nil {
		t.Fatal(err)
	}
	if d.URL != "postgres://app:hunter2@db:5432/app?sslmode=disable" {
		t.Fatalf("value itself must be intact: %q", d.URL)
	}
	if e := entry(t, c, "x.url"); strings.Contains(e.Value, "hunter2") || !strings.Contains(e.Value, "app:") || !strings.Contains(e.Value, "@db:5432") {
		t.Fatalf("got %q", e.Value)
	}
	if e := entry(t, c, "x.public"); e.Value != "https://example.com/path" {
		t.Fatalf("got %q", e.Value)
	}
}

type headersConfig struct {
	Headers map[string]string `config:"headers"`
}

// Map values (OTLP headers and the like) carry secrets under their keys.
func TestExplainRedactsSecretMapValues(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_HEADERS=Authorization=Bearer abc123,X-Api-Key=k3y,X-Tenant=acme",
	}})
	var h headersConfig
	if err := c.Bind("x", &h); err != nil {
		t.Fatal(err)
	}
	e := entry(t, c, "x.headers")
	if strings.Contains(e.Value, "abc123") || strings.Contains(e.Value, "k3y") || !strings.Contains(e.Value, "X-Tenant=acme") {
		t.Fatalf("headers: %q", e.Value)
	}
}

// A section that a module bound but got wrong is reported once, as wrong,
// not a second time as unknown.
func TestFailedSectionIsNotUnused(t *testing.T) {
	f := writeFile(t, "x.yaml", "app:\n  port: 0\nother:\n  nope: 1\n")
	c := load(t, config.Options{Files: []string{f}})
	v := validated{}
	if err := c.Bind("app", &v); err == nil {
		t.Fatal("validation passed")
	}
	if got := c.Unused(); !slices.Equal(got, []string{"other"}) {
		t.Fatalf("unused = %v", got)
	}
}

// A misspelled variable must not be ignored silently.
func TestUnusedEnvReportsUnknownVariables(t *testing.T) {
	pw := writeFile(t, "pw", "s3cret")
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_SERVER_ADDR=:1",
		"TEGEL_SERVER_PASSWORD_FILE=" + pw,
		"TEGEL_SERVER_TLS_CERT=c",
		"TEGEL_SERVER_TRUSTED_PROXY=172.18.0.0/16",
		"TEGEL_MANAGEMNT_ADDR=:9090",
		"TEGELX=1",
		"HOME=/root",
	}})
	bind(t, c)
	if got := c.UnusedEnv(); !slices.Equal(got, []string{"TEGEL_MANAGEMNT_ADDR", "TEGEL_SERVER_TRUSTED_PROXY"}) {
		t.Fatalf("unused env = %v", got)
	}
}

// Variables of a section that failed to bind are reported with that
// failure, not a second time as unknown.
func TestUnusedEnvSkipsFailedSections(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_APP_PORT=0", "TEGEL_APP_PROT=1"}})
	v := validated{}
	if err := c.Bind("app", &v); err == nil {
		t.Fatal("validation passed")
	}
	if got := c.UnusedEnv(); len(got) != 0 {
		t.Fatalf("unused env = %v", got)
	}
}

func TestUnusedEnvWithoutPrefixIsEmpty(t *testing.T) {
	c := load(t, config.Options{Environ: []string{"TEGEL_NOPE=1"}})
	bind(t, c)
	if got := c.UnusedEnv(); len(got) != 0 {
		t.Fatalf("unused env = %v", got)
	}
}

// NAME and NAME_FILE together are ambiguous: one would win silently.
func TestEnvAndEnvFileTogetherIsAnError(t *testing.T) {
	pw := writeFile(t, "pw", "s3cret")
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_PASSWORD=x", "TEGEL_SERVER_PASSWORD_FILE=" + pw}})
	s := defaults()
	if err := c.Bind("server", &s); err == nil || !strings.Contains(err.Error(), "TEGEL_SERVER_PASSWORD_FILE") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckPath(t *testing.T) {
	for _, ok := range []string{"/manage", "/a/b-c_d.e", "/"} {
		if err := config.CheckPath("x.path", ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "manage", "/manage/", "/a/{id}", "/a/*", "/a b", "/a?b", "/a#b", "//a"} {
		if err := config.CheckPath("x.path", bad); err == nil || !strings.Contains(err.Error(), "x.path") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// Structs written before the rename still bind, for one train.
func TestLegacyKoanfTagsStillBind(t *testing.T) {
	type legacy struct {
		ReadTimeout time.Duration `koanf:"read_timeout"`
		TLS         struct {
			Cert string `koanf:"cert"`
		} `koanf:"tls"`
	}
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{"TEGEL_SERVER_READ_TIMEOUT=3s", "TEGEL_SERVER_TLS_CERT=/c.pem"}})
	var s legacy
	if err := c.Bind("server", &s); err != nil {
		t.Fatal(err)
	}
	if s.ReadTimeout != 3*time.Second || s.TLS.Cert != "/c.pem" {
		t.Fatalf("got %+v", s)
	}
}

type keyringConfig struct {
	Keys    map[string]string `config:"keys" secret:"true"`
	Primary string            `config:"primary"`
	Seed    string            `config:"seed" secret:"true"`
}

// Fields tagged secret:"true" are redacted whatever their name: a map
// shows its keys but not its values.
func TestExplainRedactsFieldsTaggedSecret(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_KEYS=k1=c2VjcmV0bWFzdGVya2V5,k2=b3RoZXJrZXk",
		"TEGEL_X_PRIMARY=k1",
		"TEGEL_X_SEED=s33d",
	}})
	var k keyringConfig
	if err := c.Bind("x", &k); err != nil {
		t.Fatal(err)
	}
	if k.Keys["k1"] != "c2VjcmV0bWFzdGVya2V5" || k.Seed != "s33d" {
		t.Fatalf("values themselves must be intact: %+v", k)
	}
	if e := entry(t, c, "x.keys"); e.Value != "k1=******,k2=******" {
		t.Fatalf("keys: %q", e.Value)
	}
	if e := entry(t, c, "x.seed"); e.Value != "******" {
		t.Fatalf("seed: %q", e.Value)
	}
	if e := entry(t, c, "x.primary"); e.Value != "k1" {
		t.Fatalf("primary: %q", e.Value)
	}
}

// pgx and lib/pq also take the password as a query parameter.
func TestExplainRedactsPasswordsInURLQueries(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_URL=postgres://db/app?sslmode=disable&password=hunter2&sslpassword=c3rtpass",
	}})
	var d dsnConfig
	if err := c.Bind("x", &d); err != nil {
		t.Fatal(err)
	}
	e := entry(t, c, "x.url")
	if strings.Contains(e.Value, "hunter2") || strings.Contains(e.Value, "c3rtpass") || !strings.Contains(e.Value, "sslmode=disable") || !strings.Contains(e.Value, "postgres://db/app") {
		t.Fatalf("got %q", e.Value)
	}
}

// A map key given twice in an env value is a mistake (two keyring keys
// with one id): refuse it instead of keeping only the last.
func TestEnvMapWithDuplicateKeysIsAnError(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_KEYS=k1=Zmlyc3Q,k1=c2Vjb25k",
	}})
	var k keyringConfig
	err := c.Bind("x", &k)
	if err == nil || !strings.Contains(err.Error(), "k1") || strings.Contains(err.Error(), "Zmlyc3Q") {
		t.Fatalf("got %v", err)
	}
}

// A URL that doesn't parse is still shown without its password.
func TestExplainRedactsPasswordsInURLsThatDontParse(t *testing.T) {
	c := load(t, config.Options{EnvPrefix: "TEGEL", Environ: []string{
		"TEGEL_X_URL=postgres://app:hun%zzter2@db/app?password=s3cret",
	}})
	var d dsnConfig
	if err := c.Bind("x", &d); err != nil {
		t.Fatal(err)
	}
	if e := entry(t, c, "x.url"); strings.Contains(e.Value, "hun") || strings.Contains(e.Value, "s3cret") || !strings.Contains(e.Value, "db/app") {
		t.Fatalf("got %q", e.Value)
	}
}
