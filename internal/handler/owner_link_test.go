package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// Anyone can tell the owner (docs/adr/2026-12-05-anyone-can-tell-the-owner.md).
// The visitor's "know who runs this?" link rides on the same switch as an
// admin's intro, and the SPA learns it from the public instance payload,
// because the visitor who sees the link is usually signed out.
func TestOwnerLink_TheInstanceSaysWhetherOutreachIsOn(t *testing.T) {
	db := setupTestDB(t)

	instance := func() map[string]interface{} {
		w := httptest.NewRecorder()
		handler.Instance(db, testConfig())(w, httptest.NewRequest(http.MethodGet, "/api/v1/instance", nil))
		var got map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("instance: %v (%s)", err, w.Body.String())
		}
		return got
	}

	if got := instance(); got["outreach_enabled"] != true {
		t.Fatalf("default outreach_enabled = %v, want true", got["outreach_enabled"])
	}
	if err := settings.Set(db, settings.KeyOutreachEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	if got := instance(); got["outreach_enabled"] != false {
		t.Errorf("after switching outreach off, outreach_enabled = %v, want false", got["outreach_enabled"])
	}
}
