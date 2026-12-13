package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Onboarder runs the server side of Meta's Embedded Signup for a Tech Provider: it exchanges
// the code the browser got for the business's token, subscribes the app to the business's
// webhooks and registers the number.
type Onboarder struct {
	BaseURL   string // https://graph.facebook.com/v{version}
	AppID     string
	AppSecret string
	Client    *http.Client
}

// PhoneNumber is one number on a Messaging account.
type PhoneNumber struct {
	ID                 string `json:"id"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
}

func (o *Onboarder) client() *http.Client {
	if o.Client != nil {
		return o.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// ExchangeCode trades the Embedded Signup code (valid for minutes) for the business's token.
func (o *Onboarder) ExchangeCode(ctx context.Context, code string) (string, error) {
	q := url.Values{"client_id": {o.AppID}, "client_secret": {o.AppSecret}, "code": {code}}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := o.do(ctx, http.MethodGet, "/oauth/access_token?"+q.Encode(), "", nil, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("Meta returned no access token")
	}
	return out.AccessToken, nil
}

// Subscribe makes Meta send the Messaging account's webhooks to this app.
func (o *Onboarder) Subscribe(ctx context.Context, wabaID, token string) error {
	return o.do(ctx, http.MethodPost, "/"+url.PathEscape(wabaID)+"/subscribed_apps", token, nil, nil)
}

// Unsubscribe stops the Messaging account's webhooks to this app.
func (o *Onboarder) Unsubscribe(ctx context.Context, wabaID, token string) error {
	return o.do(ctx, http.MethodDelete, "/"+url.PathEscape(wabaID)+"/subscribed_apps", token, nil, nil)
}

// Register turns on Cloud API messaging for a number, setting its two-step verification PIN.
// Numbers onboarded with coexistence are registered already and must not be registered again.
func (o *Onboarder) Register(ctx context.Context, phoneNumberID, token, pin string) error {
	return o.do(ctx, http.MethodPost, "/"+url.PathEscape(phoneNumberID)+"/register", token,
		map[string]any{"messaging_product": "whatsapp", "pin": pin}, nil)
}

// Number returns one number's display form and verified name.
func (o *Onboarder) Number(ctx context.Context, phoneNumberID, token string) (*PhoneNumber, error) {
	var out PhoneNumber
	err := o.do(ctx, http.MethodGet, "/"+url.PathEscape(phoneNumberID)+"?fields=id,display_phone_number,verified_name", token, nil, &out)
	return &out, err
}

// Numbers lists the numbers on a Messaging account (coexistence signup reports only the account).
func (o *Onboarder) Numbers(ctx context.Context, wabaID, token string) ([]PhoneNumber, error) {
	var out struct {
		Data []PhoneNumber `json:"data"`
	}
	err := o.do(ctx, http.MethodGet, "/"+url.PathEscape(wabaID)+"/phone_numbers?fields=id,display_phone_number,verified_name", token, nil, &out)
	return out.Data, err
}

func (o *Onboarder) do(ctx context.Context, method, path, token string, body any, out any) error {
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(o.BaseURL, "/")+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := o.client().Do(req)
	if err != nil {
		// A *url.Error repeats the URL, which for the code exchange holds the app secret.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("Meta request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return parseAPIError(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode Meta response: %w", err)
	}
	return nil
}
