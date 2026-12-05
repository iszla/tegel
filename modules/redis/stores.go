package redis

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/iszla/tegel/modules/ratelimit"
	"github.com/iszla/tegel/modules/session"
)

// globEscape escapes glob metacharacters for SCAN MATCH.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[]\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// CacheStore implements cache.Store.
type CacheStore struct{ r *Redis }

// NewCacheStore returns a cache.Store on r: cache.New[K, V](app, name,
// cache.WithStore(redis.NewCacheStore(rd))).
func NewCacheStore(r *Redis) *CacheStore { return &CacheStore{r: r} }

func (s *CacheStore) key(k string) string { return s.r.Key("cache", k) }

// Get implements cache.Store.
func (s *CacheStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	v, err := s.r.client.Get(ctx, s.key(key)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, false, nil
	}
	return v, err == nil, err
}

// Set implements cache.Store.
func (s *CacheStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.r.client.Set(ctx, s.key(key), value, ttl).Err()
}

// Delete implements cache.Store.
func (s *CacheStore) Delete(ctx context.Context, key string) error {
	return s.r.client.Del(ctx, s.key(key)).Err()
}

// Clear implements cache.Store, with SCAN + UNLINK (no blocking KEYS).
func (s *CacheStore) Clear(ctx context.Context, prefix string) error {
	iter := s.r.client.Scan(ctx, 0, globEscape(s.key(prefix))+"*", 500).Iterator()
	var batch []string
	for key := range iter.Vals(ctx) {
		batch = append(batch, key)
		if len(batch) == 500 {
			if err := s.r.client.Unlink(ctx, batch...).Err(); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := iter.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		return s.r.client.Unlink(ctx, batch...).Err()
	}
	return nil
}

// RateStore implements ratelimit.Store with GCRA in a Lua script: one key
// per bucket, atomic across replicas.
type RateStore struct{ r *Redis }

// NewRateStore returns a ratelimit.Store on r.
func NewRateStore(r *Redis) *RateStore { return &RateStore{r: r} }

//nolint:gochecknoglobals // immutable script, shared so EVALSHA caching works
var gcra = goredis.NewScript(`
local now = tonumber(ARGV[1])
local interval = tonumber(ARGV[2])
local period = tonumber(ARGV[3])
local tat = tonumber(redis.call('GET', KEYS[1]) or now)
if tat < now then tat = now end
local newtat = tat + interval
local allow_at = newtat - period
if allow_at > now then return {0, allow_at - now} end
-- times are microseconds; PX wants milliseconds
redis.call('SET', KEYS[1], newtat, 'PX', math.ceil((newtat - now) / 1000))
return {1, 0}
`)

// Take implements ratelimit.Store.
func (s *RateStore) Take(ctx context.Context, key string, rate ratelimit.Rate, now time.Time) (bool, time.Duration, error) {
	interval := rate.Period / time.Duration(rate.Limit)
	res, err := gcra.Run(ctx, s.r.client, []string{s.r.Key(key)}, now.UnixMicro(), interval.Microseconds(), rate.Period.Microseconds()).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	return res[0] == 1, time.Duration(res[1]) * time.Microsecond, nil
}

// Reset implements ratelimit.Store.
func (s *RateStore) Reset(ctx context.Context, key string) error {
	return s.r.client.Del(ctx, s.r.Key(key)).Err()
}

// SessionStore implements session.OwnerStore. Sessions expire through
// Redis TTLs; owners are indexed in sets.
type SessionStore struct{ r *Redis }

// NewSessionStore returns a session store on r:
// session.New(app, session.WithStore(redis.NewSessionStore(rd))).
func NewSessionStore(r *Redis) *SessionStore { return &SessionStore{r: r} }

func (s *SessionStore) key(k string) string      { return s.r.Key("session", k) }
func (s *SessionStore) ownerKey(o string) string { return s.r.Key("session-owner", o) }

// Load implements session.Store.
func (s *SessionStore) Load(ctx context.Context, key string) (session.Record, bool, error) {
	m, err := s.r.client.HGetAll(ctx, s.key(key)).Result()
	if err != nil || len(m) == 0 {
		return session.Record{}, false, err
	}
	created, _ := strconv.ParseInt(m["created"], 10, 64)
	expires, _ := strconv.ParseInt(m["expires"], 10, 64)
	return session.Record{Data: []byte(m["data"]), Created: time.UnixMilli(created), Expires: time.UnixMilli(expires), Owner: m["owner"]}, true, nil
}

// Save implements session.Store.
func (s *SessionStore) Save(ctx context.Context, key string, rec session.Record) error {
	k := s.key(key)
	old, err := s.r.client.HGet(ctx, k, "owner").Result()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return err
	}
	_, err = s.r.client.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.HSet(ctx, k, "data", rec.Data, "created", rec.Created.UnixMilli(), "expires", rec.Expires.UnixMilli(), "owner", rec.Owner)
		p.PExpireAt(ctx, k, rec.Expires)
		if old != "" && old != rec.Owner {
			p.SRem(ctx, s.ownerKey(old), key)
		}
		if rec.Owner != "" {
			ok := s.ownerKey(rec.Owner)
			p.SAdd(ctx, ok, key)
			p.Do(ctx, "PEXPIREAT", ok, rec.Expires.UnixMilli(), "NX")
			p.Do(ctx, "PEXPIREAT", ok, rec.Expires.UnixMilli(), "GT")
		}
		return nil
	})
	return err
}

// updateScript rewrites a session hash only if it still exists.
const updateScript = `if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], 'data', ARGV[1], 'created', ARGV[2], 'expires', ARGV[3], 'owner', ARGV[4])
redis.call('PEXPIREAT', KEYS[1], ARGV[3])
return 1`

// Update implements session.Store.
func (s *SessionStore) Update(ctx context.Context, key string, rec session.Record) (bool, error) {
	k := s.key(key)
	old, err := s.r.client.HGet(ctx, k, "owner").Result()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return false, err
	}
	n, err := s.r.client.Eval(ctx, updateScript, []string{k}, rec.Data, rec.Created.UnixMilli(), rec.Expires.UnixMilli(), rec.Owner).Int()
	if err != nil || n == 0 {
		return false, err
	}
	_, err = s.r.client.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		if old != "" && old != rec.Owner {
			p.SRem(ctx, s.ownerKey(old), key)
		}
		if rec.Owner != "" {
			ok := s.ownerKey(rec.Owner)
			p.SAdd(ctx, ok, key)
			p.Do(ctx, "PEXPIREAT", ok, rec.Expires.UnixMilli(), "NX")
			p.Do(ctx, "PEXPIREAT", ok, rec.Expires.UnixMilli(), "GT")
		}
		return nil
	})
	return true, err
}

// Delete implements session.Store.
func (s *SessionStore) Delete(ctx context.Context, key string) error {
	k := s.key(key)
	owner, err := s.r.client.HGet(ctx, k, "owner").Result()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return err
	}
	_, err = s.r.client.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Del(ctx, k)
		if owner != "" {
			p.SRem(ctx, s.ownerKey(owner), key)
		}
		return nil
	})
	return err
}

// DeleteExpired implements session.Store: Redis expires keys itself.
func (s *SessionStore) DeleteExpired(context.Context, time.Time) (int, error) { return 0, nil }

// DeleteOwner implements session.OwnerStore.
func (s *SessionStore) DeleteOwner(ctx context.Context, owner, except string) (int, error) {
	if owner == "" {
		return 0, nil
	}
	ok := s.ownerKey(owner)
	keys, err := s.r.client.SMembers(ctx, ok).Result()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, key := range keys {
		if key == except {
			continue
		}
		del, err := s.r.client.Del(ctx, s.key(key)).Result()
		if err != nil {
			return n, err
		}
		n += int(del)
		if err := s.r.client.SRem(ctx, ok, key).Err(); err != nil {
			return n, err
		}
	}
	return n, nil
}
