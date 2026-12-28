package handler

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/maidulcu/masaar-crm/internal/repo"
)

// A company that never saved a market data token gets an empty value, not an error, and
// never another company's token.
func TestBOS24SettingsBeforeFirstSave(t *testing.T) {
	le := newLeadEnv(t)
	h := NewSettingsHandler(repo.NewSettingsRepo(le.pool), repo.NewCompanySettingsRepo(le.pool))
	app := fiber.New()
	for prefix, who := range map[string][2]uuid.UUID{"/a": {le.a, le.admin}, "/b": {le.b, le.adminB}} {
		g := app.Group(prefix, func(c *fiber.Ctx) error {
			c.Locals("company_id", who[0].String())
			c.Locals("user_id", who[1])
			return c.Next()
		})
		g.Get("/settings/bos24", h.GetBOS24Settings)
		g.Patch("/settings/bos24", h.UpdateBOS24Settings)
	}
	e := &cdEnv{leadEnv: le, app2: app}
	check := func(path, want string) {
		t.Helper()
		code, body := e.req(t, http.MethodGet, path, nil)
		if code != http.StatusOK || body["setting_key"] != "bos24_api_token" || body["setting_value"] != want {
			t.Fatalf("GET %s: got %d %v, want 200 with value %q", path, code, body, want)
		}
	}

	check("/a/settings/bos24", "")
	if code, body := e.req(t, http.MethodPatch, "/a/settings/bos24", fiber.Map{"token": "test-token-a"}); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	check("/a/settings/bos24", "test-token-a")
	check("/b/settings/bos24", "")
}
