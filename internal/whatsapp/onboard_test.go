package whatsapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnboarderCalls(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		switch {
		case r.URL.Path == "/oauth/access_token":
			if r.URL.Query().Get("client_secret") != "s3cret" || r.URL.Query().Get("code") != "c0de" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":{"message":"bad code","code":100}}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"BIZ","token_type":"bearer"}`))
		case strings.HasSuffix(r.URL.Path, "/phone_numbers"):
			_, _ = w.Write([]byte(`{"data":[{"id":"111","display_phone_number":"+971 4 000 0000","verified_name":"Acme"}]}`))
		default:
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	defer srv.Close()
	o := &Onboarder{BaseURL: srv.URL, AppID: "app", AppSecret: "s3cret"}
	ctx := context.Background()

	tok, err := o.ExchangeCode(ctx, "c0de")
	if err != nil || tok != "BIZ" {
		t.Fatalf("ExchangeCode = %q, %v", tok, err)
	}
	if _, err := o.ExchangeCode(ctx, "wrong"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("bad code error = %v", err)
	}
	nums, err := o.Numbers(ctx, "222", tok)
	if err != nil || len(nums) != 1 || nums[0].ID != "111" {
		t.Fatalf("Numbers = %v, %v", nums, err)
	}
	if err := o.Subscribe(ctx, "222", tok); err != nil {
		t.Fatal(err)
	}
	if err := o.Register(ctx, "111", tok, "123456"); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	var body map[string]string
	_ = json.Unmarshal([]byte(last[strings.Index(last, "{"):]), &body)
	if !strings.HasPrefix(last, "POST /111/register Bearer BIZ") || body["pin"] != "123456" || body["messaging_product"] != "whatsapp" {
		t.Fatalf("register request = %s", last)
	}
	if seen[3] != "POST /222/subscribed_apps Bearer BIZ " {
		t.Fatalf("subscribe request = %q", seen[3])
	}
}

// A network failure must not leak the app secret through the URL in the error.
func TestOnboarderErrorHidesSecret(t *testing.T) {
	o := &Onboarder{BaseURL: "http://127.0.0.1:1", AppID: "app", AppSecret: "s3cret"}
	_, err := o.ExchangeCode(context.Background(), "c0de")
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("error = %v", err)
	}
}

func TestRouterFixedAndNil(t *testing.T) {
	s := NewSender(&SenderConfig{PhoneNumberID: "1", AccessToken: "t"})
	if !Fixed(s).For(context.Background(), "").IsConfigured() {
		t.Fatal("Fixed router lost its sender")
	}
	if Fixed(s).For(context.Background(), "2").IsConfigured() {
		t.Fatal("a thread on another number was given the fixed number")
	}
	var r *Router
	if r.For(context.Background(), "").IsConfigured() || r.Enabled() {
		t.Fatal("nil router configured")
	}
}
