package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMeHidesAIPermissionWhileFeatureIsOff(t *testing.T) {
	admin := &User{ID: 1, Perm: Permissions{Admin: true, UseAI: true, AIScreenshot: true, DeviceGroups: []int64{}}}
	for _, c := range []struct{ ai, shots, wantAI, wantShots bool }{
		{false, false, false, false},
		{false, true, false, false}, // screenshots need the assistant itself
		{true, false, true, false},
		{true, true, true, true},
	} {
		s := &Server{cfg: &Config{}, sys: &systemStore{value: SystemSettings{AI: AISettings{Enabled: c.ai, Screenshots: c.shots}}}}
		r := httptest.NewRequest(http.MethodGet, "/api/core/me", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, admin))
		w := httptest.NewRecorder()
		s.handleMe(w, r)
		var me struct {
			AIEnabled   bool `json:"ai_enabled"`
			Permissions struct {
				UseAI        bool `json:"use_ai"`
				AIScreenshot bool `json:"ai_screenshot"`
			} `json:"permissions"`
		}
		if err := json.NewDecoder(w.Body).Decode(&me); err != nil {
			t.Fatal(err)
		}
		if me.Permissions.UseAI != c.wantAI || me.AIEnabled != c.wantAI || me.Permissions.AIScreenshot != c.wantShots {
			t.Errorf("ai enabled=%v screenshots=%v: use_ai=%v ai_enabled=%v ai_screenshot=%v",
				c.ai, c.shots, me.Permissions.UseAI, me.AIEnabled, me.Permissions.AIScreenshot)
		}
	}
}
