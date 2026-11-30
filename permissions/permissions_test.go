package permissions

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func jwt(sub, business string, exp time.Time) string {
	body := fmt.Sprintf(`{"sub":%q,"businessId":%q,"exp":%d}`, sub, business, exp.Unix())
	return "h." + base64.RawURLEncoding.EncodeToString([]byte(body)) + ".s"
}

func server(t *testing.T, calls *atomic.Int32, held *atomic.Bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") == "" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		time.Sleep(50 * time.Millisecond)
		fmt.Fprintf(w, `{"success":true,"data":[{"permission":{"name":"View Deliveries"},"accessLevel":{"isEnabled":%v}}]}`, held.Load())
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestBurstOnAColdTokenMakesOneCall(t *testing.T) {
	var calls atomic.Int32
	var held atomic.Bool
	held.Store(true)
	k := New(nil, server(t, &calls, &held).URL)
	tok := jwt("u1", "b1", time.Now().Add(time.Hour))
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := k.Holds(context.Background(), "Bearer "+tok, "View Deliveries"); err != nil || !ok {
				t.Errorf("%v %v", ok, err)
			}
		}()
	}
	wg.Wait()
	for i := 0; i < 20; i++ {
		_, _ = k.Holds(context.Background(), tok, "View Deliveries")
	}
	if calls.Load() != 1 {
		t.Fatalf("70 checks made %d calls", calls.Load())
	}
}

func TestAnEntryEndsWithItsToken(t *testing.T) {
	var calls atomic.Int32
	var held atomic.Bool
	k := New(nil, server(t, &calls, &held).URL)
	now := time.Now()
	k.now = func() time.Time { return now }
	tok := jwt("u1", "b1", now.Add(5*time.Second))
	_, _ = k.Holds(context.Background(), tok, "View Deliveries")
	now = now.Add(6 * time.Second)
	_, _ = k.Holds(context.Background(), tok, "View Deliveries")
	if calls.Load() != 2 {
		t.Fatalf("an expired token's list was reused: %d calls", calls.Load())
	}
}

func TestAnAddonEventForTheBusinessDropsItsLists(t *testing.T) {
	var calls atomic.Int32
	var held atomic.Bool
	k := New(nil, server(t, &calls, &held).URL)
	a, b := jwt("u1", "b1", time.Now().Add(time.Hour)), jwt("u2", "b2", time.Now().Add(time.Hour))
	if ok, _ := k.Holds(context.Background(), a, "View Deliveries"); ok {
		t.Fatal("not held yet")
	}
	_, _ = k.Holds(context.Background(), b, "View Deliveries")
	held.Store(true)
	k.OnEvent("addon.subscribed", []byte(`{"businessId":"b1"}`))
	k.OnEvent("sale.completed", []byte(`{"businessId":"b2"}`))
	if ok, _ := k.Holds(context.Background(), a, "View Deliveries"); !ok {
		t.Fatal("the add-on event must refresh b1's list")
	}
	_, _ = k.Holds(context.Background(), b, "View Deliveries")
	if calls.Load() != 3 {
		t.Fatalf("calls %d, want 3 (b2 untouched by an unrelated event)", calls.Load())
	}
}

func TestAFailedReadIsAnErrorNotNotHeld(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	if _, err := New(nil, srv.URL).Holds(context.Background(), jwt("u", "b", time.Now().Add(time.Hour)), "X"); err == nil {
		t.Fatal("expected an error")
	}
}
