// Package config loads layered configuration into typed, per-module structs.
//
// Precedence, lowest to highest: the values already in the target struct
// (framework defaults overlaid with code options), YAML files in order, then
// environment variables. Each module binds one top-level section.
//
// Environment variables are derived from the struct's keys, so keys may
// contain underscores without ambiguity: server.read_timeout is read from
// PREFIX_SERVER_READ_TIMEOUT. Appending _FILE reads the value from a file
// (for Docker secrets). Slices take comma-separated values and maps take
// comma-separated key=value pairs.
package config

import (
	"encoding"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"go.yaml.in/yaml/v3"
)

// Options controls where configuration is read from.
type Options struct {
	// Files are YAML files that must exist, applied in order.
	Files []string
	// OptionalFiles are YAML files applied (before Files) only if they exist.
	OptionalFiles []string
	// EnvPrefix enables environment variables named PREFIX_SECTION_KEY.
	// Empty disables environment lookup.
	EnvPrefix string
	// Environ is the environment in os.Environ() form.
	Environ []string
}

// Entry is one effective configuration value and where it came from.
type Entry struct {
	Key    string
	Value  string
	Source string
}

type fileLayer struct {
	name string
	data map[string]any
}

type leaf struct {
	path   []string
	source string
}

type boundSection struct {
	target any
	leaves []leaf
}

// Config holds the loaded layers and the sections bound so far.
type Config struct {
	files  []fileLayer
	prefix string
	env    map[string]string
	bound  map[string]*boundSection
	// claimed holds every section a Bind call asked for, bound or not.
	claimed map[string]bool
}

// Load reads all files and the environment. It does not bind anything.
func Load(o Options) (*Config, error) {
	c := &Config{prefix: o.EnvPrefix, env: map[string]string{}, bound: map[string]*boundSection{}, claimed: map[string]bool{}}
	for _, f := range o.OptionalFiles {
		if err := c.addFile(f, true); err != nil {
			return nil, err
		}
	}
	for _, f := range o.Files {
		if err := c.addFile(f, false); err != nil {
			return nil, err
		}
	}
	for _, kv := range o.Environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			c.env[k] = v
		}
	}
	return c, nil
}

func (c *Config) addFile(name string, optional bool) error {
	raw, err := os.ReadFile(name) //nolint:gosec // config paths are chosen by the operator
	if optional && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config file: %w", err)
	}
	data := map[string]any{}
	if err := yaml.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("config file %s: %w", name, err)
	}
	c.files = append(c.files, fileLayer{name: name, data: data})
	return nil
}

// Bind overlays the files and environment for section onto target, which
// must be a pointer to a struct holding the defaults. Unknown keys, invalid
// values and a failing Validate() error method are reported as errors.
func (c *Config) Bind(section string, target any) error {
	rv := reflect.ValueOf(target)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("config section %q: target must be a pointer to a struct, got %T", section, target)
	}
	if _, dup := c.bound[section]; dup {
		return fmt.Errorf("config section %q is bound twice", section)
	}
	c.claimed[section] = true

	fields := walk(rv.Elem(), nil)
	values := map[string]any{}
	bs := &boundSection{target: target}
	for _, f := range fields {
		bs.leaves = append(bs.leaves, leaf{path: f.path, source: "default"})
	}

	var errs []error
	for _, fl := range c.files {
		sub, ok := fl.data[section]
		if !ok {
			continue
		}
		subMap, ok := sub.(map[string]any)
		if !ok {
			errs = append(errs, fmt.Errorf("config section %q in %s must be a mapping", section, fl.name))
			continue
		}
		errs = append(errs, unknownKeys(section, subMap, fields, nil)...)
		for i, f := range fields {
			if v, ok := lookup(subMap, f.path); ok {
				values[strings.Join(f.path, ".")] = v
				bs.leaves[i].source = "file:" + fl.name
			}
		}
	}

	if c.prefix != "" {
		for i, f := range fields {
			v, src, ok, err := c.envValue(section, f)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if ok {
				values[strings.Join(f.path, ".")] = v
				bs.leaves[i].source = src
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}

	if err := decode(nest(values), target); err != nil {
		return fmt.Errorf("config section %q: %w", section, err)
	}
	if v, ok := target.(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return fmt.Errorf("config section %q: %w", section, err)
		}
	}
	c.bound[section] = bs
	return nil
}

func (c *Config) envValue(section string, f field) (value any, source string, ok bool, err error) {
	name := c.envName(section, f.path)
	raw, found := c.env[name]
	file, fileFound := c.env[name+"_FILE"]
	source = "env:" + name
	if found && fileFound {
		return nil, "", false, fmt.Errorf("config: both %s and %s are set; set one", name, name+"_FILE")
	}
	if !found {
		if !fileFound {
			return nil, "", false, nil
		}
		source = "env:" + name + "_FILE"
		b, err := os.ReadFile(file) //nolint:gosec // reading a secret file named by the operator is the point
		if err != nil {
			return nil, "", false, fmt.Errorf("config %s: %w", name+"_FILE", err)
		}
		raw = strings.TrimRight(string(b), "\r\n")
	}
	if f.kind == reflect.Map {
		pairs, err := parsePairs(raw)
		if err != nil {
			return nil, "", false, fmt.Errorf("config %s: %w", name, err)
		}
		return pairs, source, true, nil
	}
	return raw, source, true, nil
}

func parsePairs(s string) (map[string]any, error) {
	out := map[string]any{}
	for pair := range strings.SplitSeq(s, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(pair), "="); ok {
			if _, dup := out[k]; dup {
				return nil, fmt.Errorf("key %q is given twice", k)
			}
			out[k] = v
		}
	}
	return out, nil
}

// Unused returns the top-level file sections that no Bind call claimed.
func (c *Config) Unused() []string {
	set := map[string]bool{}
	for _, fl := range c.files {
		for k := range fl.data {
			if !c.claimed[k] {
				set[k] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// UnusedEnv returns the environment variables with the prefix that no
// bound key reads (as NAME or NAME_FILE): misspelled keys or sections.
// Variables of sections that failed to bind are left out; that failure is
// reported already.
func (c *Config) UnusedEnv() []string {
	if c.prefix == "" {
		return nil
	}
	used := map[string]bool{}
	for section, bs := range c.bound {
		for _, l := range bs.leaves {
			name := c.envName(section, l.path)
			used[name], used[name+"_FILE"] = true, true
		}
	}
	var failed []string
	for section := range c.claimed {
		if c.bound[section] == nil {
			failed = append(failed, strings.ToUpper(c.prefix+"_"+section+"_"))
		}
	}
	var out []string
	for name := range c.env {
		if !strings.HasPrefix(name, c.prefix+"_") || used[name] {
			continue
		}
		if slices.ContainsFunc(failed, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func (c *Config) envName(section string, path []string) string {
	return strings.ToUpper(c.prefix + "_" + section + "_" + strings.Join(path, "_"))
}

// Explain lists every bound value, its effective value and its source,
// sorted by key. Values of secret-looking keys, of fields tagged
// `secret:"true"` (map keys stay visible) and URL passwords are redacted.
func (c *Config) Explain() []Entry {
	var out []Entry
	for section, bs := range c.bound {
		cur := map[string]field{}
		for _, f := range walk(reflect.ValueOf(bs.target).Elem(), nil) {
			cur[strings.Join(f.path, ".")] = f
		}
		for _, l := range bs.leaves {
			key := strings.Join(l.path, ".")
			f := cur[key]
			secret := f.secret || isSecret(l.path[len(l.path)-1])
			value := format(f.value, secret)
			if secret && value != "" && f.kind != reflect.Map {
				value = "******"
			}
			value = redactURLPassword(value)
			out = append(out, Entry{Key: section + "." + key, Value: value, Source: l.source})
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// redactURLPassword hides the password in values like
// postgres://user:pass@host/db, and secret-looking query parameters such as
// postgres://host/db?password=pass.
func redactURLPassword(v string) string {
	if !strings.Contains(v, "://") {
		return v
	}
	u, err := url.Parse(v)
	if err != nil {
		return redactRawURL(v)
	}
	changed := false
	if u.RawQuery != "" {
		params := strings.Split(u.RawQuery, "&")
		for i, p := range params {
			if k, _, ok := strings.Cut(p, "="); ok && isSecret(k) {
				params[i] = k + "=******"
				changed = true
			}
		}
		u.RawQuery = strings.Join(params, "&")
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "xxxxx")
			changed = true
		}
	}
	if !changed {
		return v
	}
	return strings.Replace(u.String(), "xxxxx", "******", 1)
}

func isSecret(name string) bool {
	name = strings.ToLower(name)
	for _, s := range []string{"password", "secret", "token", "api_key", "apikey", "api-key", "private_key", "authorization", "cookie", "credential"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

// tagName is a field's `config:"…"` name, or its legacy `config:"…"` name
// (accepted for one release train after the rename).
func tagName(sf reflect.StructField) string {
	if v, ok := sf.Tag.Lookup("config"); ok {
		return v
	}
	return sf.Tag.Get("koanf")
}

type field struct {
	path   []string
	kind   reflect.Kind
	value  reflect.Value
	secret bool // tagged secret:"true": redacted in Explain whatever its name
}

// walk lists the leaf fields of a struct value. Nested structs recurse,
// untagged embedded structs are flattened into their parent;
// everything else (scalars, slices, maps, text-unmarshalable types) is a leaf.
func walk(v reflect.Value, prefix []string) []field {
	var out []field
	t := v.Type()
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		name := tagName(sf)
		if name == "-" {
			continue
		}
		if sf.Anonymous && name == "" && sf.Type.Kind() == reflect.Struct {
			out = append(out, walk(v.Field(i), prefix)...) // embedded: flatten into the parent
			continue
		}
		if name == "" {
			name = strings.ToLower(sf.Name)
		}
		path := append(slices.Clone(prefix), name)
		fv := v.Field(i)
		if sf.Type.Kind() == reflect.Struct && !reflect.PointerTo(sf.Type).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
			out = append(out, walk(fv, path)...)
			continue
		}
		out = append(out, field{path: path, kind: sf.Type.Kind(), value: fv, secret: sf.Tag.Get("secret") == "true"})
	}
	return out
}

func lookup(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// unknownKeys reports keys in m that do not correspond to any field.
func unknownKeys(section string, m map[string]any, fields []field, prefix []string) []error {
	var errs []error
	for k, v := range m {
		path := append(slices.Clone(prefix), k)
		switch {
		case isLeaf(fields, path):
		case isBranch(fields, path):
			if sub, ok := v.(map[string]any); ok {
				errs = append(errs, unknownKeys(section, sub, fields, path)...)
			} else {
				errs = append(errs, fmt.Errorf("config %s.%s must be a mapping", section, strings.Join(path, ".")))
			}
		default:
			errs = append(errs, fmt.Errorf("unknown config key %s.%s", section, strings.Join(path, ".")))
		}
	}
	return errs
}

func isLeaf(fields []field, path []string) bool {
	return slices.ContainsFunc(fields, func(f field) bool { return slices.Equal(f.path, path) })
}

func isBranch(fields []field, path []string) bool {
	return slices.ContainsFunc(fields, func(f field) bool {
		return len(f.path) > len(path) && slices.Equal(f.path[:len(path)], path)
	})
}

// nest turns dotted keys into nested maps for decoding.
func nest(flat map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range flat {
		parts := strings.Split(k, ".")
		m := out
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[p] = next
			}
			m = next
		}
		m[parts[len(parts)-1]] = v
	}
	return out
}

func decode(input map[string]any, target any) error {
	d, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		TagName:          "config,koanf", // koanf: structs from before the rename, for one train
		Squash:           true,           // embedded structs are flattened, matching walk
		WeaklyTypedInput: true,
		Result:           target,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			mapstructure.StringToSliceHookFunc(","),
			mapstructure.TextUnmarshallerHookFunc(),
		),
	})
	if err != nil {
		return err
	}
	return d.Decode(input)
}

// format renders a value for Explain. Map values are redacted when secret
// is set or their key looks secret.
func format(v reflect.Value, secret bool) string {
	if !v.IsValid() {
		return ""
	}
	if d, ok := reflect.TypeAssert[time.Duration](v); ok {
		return d.String()
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		parts := make([]string, v.Len())
		for i := range v.Len() {
			parts[i] = fmt.Sprint(v.Index(i).Interface())
		}
		return strings.Join(parts, ",")
	case reflect.Map:
		parts := make([]string, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			k, val := fmt.Sprint(iter.Key().Interface()), fmt.Sprint(iter.Value().Interface())
			if (secret || isSecret(k)) && val != "" {
				val = "******"
			}
			parts = append(parts, k+"="+redactURLPassword(val))
		}
		slices.Sort(parts)
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v.Interface())
	}
}

// CheckPath reports whether value, the config key's URL path, can be
// routed: it starts with "/", has no trailing "/" (other than "/" itself),
// no empty segment, and no route syntax, spaces, query or fragment.
func CheckPath(key, value string) error {
	bad := !strings.HasPrefix(value, "/") ||
		(value != "/" && strings.HasSuffix(value, "/")) ||
		strings.Contains(value, "//") ||
		strings.ContainsAny(value, "{}*?# \t\r\n")
	if bad {
		return fmt.Errorf("%s %q must be a plain URL path like /manage", key, value)
	}
	return nil
}

// redactRawURL hides the password and secret query parameters of a URL
// that url.Parse refuses, working on the text: "scheme://user:pass@host"
// and "?name=value&…".
func redactRawURL(v string) string {
	scheme, rest, _ := strings.Cut(v, "://")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, tail := rest[:end], rest[end:]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		if user, _, ok := strings.Cut(authority[:at], ":"); ok {
			authority = user + ":******" + authority[at:]
		}
	}
	if path, query, ok := strings.Cut(tail, "?"); ok {
		params := strings.Split(query, "&")
		for i, p := range params {
			if k, _, ok := strings.Cut(p, "="); ok && isSecret(k) {
				params[i] = k + "=******"
			}
		}
		tail = path + "?" + strings.Join(params, "&")
	}
	return scheme + "://" + authority + tail
}
