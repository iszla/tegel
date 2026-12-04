package blog

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// previewTTL is how long a preview link works.
const previewTTL = 24 * time.Hour

// previews signs links that show a post as it will look, to anyone who has
// the link, for a day.
type previews struct {
	key []byte
	now func() time.Time
}

func (p previews) mac(ctx context.Context, postID string, exp uint64) []byte {
	m := hmac.New(sha256.New, p.key)
	_, _ = m.Write([]byte(tenant.From(ctx) + "\x00" + postID + "\x00"))
	_ = binary.Write(m, binary.BigEndian, exp)
	return m.Sum(nil)
}

func (p previews) token(ctx context.Context, postID string) string {
	exp := uint64(p.now().Add(previewTTL).Unix()) //nolint:gosec // a time after 1970
	b := binary.BigEndian.AppendUint64(nil, exp)
	return base64.RawURLEncoding.EncodeToString(append(b, p.mac(ctx, postID, exp)...))
}

func (p previews) valid(ctx context.Context, postID, token string) bool {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 8+sha256.Size {
		return false
	}
	exp := binary.BigEndian.Uint64(b)
	if int64(exp) < p.now().Unix() { //nolint:gosec // compared, not converted back
		return false
	}
	return hmac.Equal(b[8:], p.mac(ctx, postID, exp))
}
