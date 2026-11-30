// Package permissions answers "does this caller hold permission X" from UserService's /permissions/list, the same list the
// dashboard reads, resolving it once per token.
package permissions

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/factory24/factory24-go/client"
	"golang.org/x/sync/singleflight"
)

// DefaultTTL bounds how long a list is reused; a token that expires sooner ends its entry with it.
const DefaultTTL = 60 * time.Second

const maxEntries = 10000

// InvalidatingEvents change what a caller holds; OnEvent drops the lists of the user and business they name.
var InvalidatingEvents = map[string]bool{
	"role.changed": true, "user.update": true, "user.attributes.set": true, "user.deactivated": true, "user.reactivated": true,
	"user.deleted": true, "subscription.created": true, "subscription.create": true, "subscription.new": true,
	"subscription.activated": true, "subscription.paid": true, "subscription.pilot": true, "subscription.renewed": true,
	"subscription.lapsed": true, "subscription.cancelled": true, "addon.subscribed": true, "addon.cancelled": true,
	"plan.updated": true, "plan_permissions.changed": true, "open_as.started": true, "open_as.ended": true,
}

// Checker caches each token's permission names, keyed by a hash so the token itself is never stored.
type Checker struct {
	c   *client.Client
	url string
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]entry
	flight  singleflight.Group
}

type entry struct {
	names   map[string]bool
	until   time.Time
	subject []string
}

type row struct {
	Permission  struct{ Name string } `json:"permission"`
	AccessLevel struct {
		IsEnabled bool `json:"isEnabled"`
	} `json:"accessLevel"`
}

// New reads lists from userService, e.g. "http://user-service:8080/v1/users".
func New(c *client.Client, userService string) *Checker {
	if c == nil {
		c = client.New(nil)
	}
	return &Checker{c: c, url: strings.TrimRight(userService, "/") + "/permissions/list", ttl: DefaultTTL, now: time.Now,
		entries: map[string]entry{}}
}

// FromEnv reads the UserService base URL from CLIENT.USER.
func FromEnv() *Checker {
	base := os.Getenv("CLIENT.USER")
	if base == "" {
		base = "http://user-service:8080/v1/users"
	}
	return New(nil, base)
}

// WithTTL changes how long a list is reused.
func (k *Checker) WithTTL(d time.Duration) *Checker {
	k.ttl = d
	return k
}

// Holds reports whether the token's list has name enabled. A failed read is an error, never "not held".
func (k *Checker) Holds(ctx context.Context, token, name string) (bool, error) {
	names, err := k.Names(ctx, token)
	if err != nil {
		return false, err
	}
	return names[name], nil
}

// Names returns the enabled permission names for token. The map is shared: callers must not change it.
func (k *Checker) Names(ctx context.Context, token string) (map[string]bool, error) {
	token = strings.TrimPrefix(token, "Bearer ")
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:])
	k.mu.Lock()
	e, ok := k.entries[key]
	k.mu.Unlock()
	if ok && k.now().Before(e.until) {
		return e.names, nil
	}
	v, err, _ := k.flight.Do(key, func() (any, error) {
		res, err := client.Do[[]row](ctx, k.c, client.Request{Method: http.MethodGet, URL: k.url, Token: "Bearer " + token})
		if err != nil {
			return nil, err
		}
		names := make(map[string]bool, len(res.Data))
		for _, r := range res.Data {
			if r.AccessLevel.IsEnabled {
				names[r.Permission.Name] = true
			}
		}
		exp, subject := claims(token)
		until := k.now().Add(k.ttl)
		if !exp.IsZero() && exp.Before(until) {
			until = exp
		}
		k.mu.Lock()
		if len(k.entries) >= maxEntries {
			k.entries = map[string]entry{}
		}
		k.entries[key] = entry{names: names, until: until, subject: subject}
		k.mu.Unlock()
		return names, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(map[string]bool), nil
}

// Forget drops every list belonging to one of ids (user or business ids); with no ids it drops all.
func (k *Checker) Forget(ids ...string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(ids) == 0 {
		k.entries = map[string]entry{}
		return
	}
	drop := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			drop[id] = true
		}
	}
	for key, e := range k.entries {
		for _, s := range e.subject {
			if drop[s] {
				delete(k.entries, key)
				break
			}
		}
	}
}

// OnEvent forgets the lists an invalidating event touches: the ids in its payload, or every list when it names none.
func (k *Checker) OnEvent(eventType string, payload []byte) {
	if !InvalidatingEvents[eventType] {
		return
	}
	var body map[string]any
	_ = json.Unmarshal(payload, &body)
	ids := []string{}
	for _, f := range []string{"userId", "businessId", "businessID", "subscribableId", "holderId", "id", "targetId", "vendorId"} {
		if s, ok := body[f].(string); ok && s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) == 0 {
		k.Forget()
		return
	}
	k.Forget(ids...)
}

// claims reads expiry and subject ids from an already-verified JWT without verifying it again.
func claims(token string) (time.Time, []string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, nil
	}
	var c struct {
		Exp        int64  `json:"exp"`
		Sub        string `json:"sub"`
		UserID     string `json:"userId"`
		BusinessID string `json:"businessId"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return time.Time{}, nil
	}
	var exp time.Time
	if c.Exp > 0 {
		exp = time.Unix(c.Exp, 0)
	}
	return exp, []string{c.Sub, c.UserID, c.BusinessID}
}
