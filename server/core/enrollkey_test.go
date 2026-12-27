package core

import "testing"

func TestSharedEnrollKeyFromSettingsBeforeEnv(t *testing.T) {
	s := &Server{cfg: &Config{EnrollKey: "from-env-0123456789"}}
	if got := s.enrollKey(SystemSettings{}); got != "from-env-0123456789" || s.enrollKeySource(SystemSettings{}) != "env" {
		t.Errorf("without a key in the settings: %q", got)
	}
	set := SystemSettings{EnrollKey: "from-gui-0123456789"}
	if got := s.enrollKey(set); got != "from-gui-0123456789" || s.enrollKeySource(set) != "settings" {
		t.Errorf("the key set in Administration must win: %q", got)
	}
	if m := maskedSystem(set); m.EnrollKey != "" || !m.EnrollKeySet {
		t.Errorf("the API must not return the key: %+v", m)
	}
	if none := (&Server{cfg: &Config{}}); none.enrollKeySource(SystemSettings{}) != "none" || none.enrollKey(SystemSettings{}) != "" {
		t.Error("no key anywhere: nothing to register with")
	}
}
