package core

import (
	"slices"
	"testing"
	"time"
)

func TestPermissionsAddUpOverRoles(t *testing.T) {
	support := &Role{ID: 1, Connect: true, DeviceGroups: []int64{3}}
	ai := &Role{ID: 2, UseAI: true, AIScreenshot: true, RevealPIN: true, DeviceGroups: []int64{5, 3}}
	p := combinePermissions([]*Role{support, ai}, []int64{9})
	if p.Admin || !p.Connect || !p.UseAI || !p.AIScreenshot || !p.RevealPIN || p.EditDevices {
		t.Errorf("combined flags wrong: %+v", p)
	}
	if !slices.Equal(p.DeviceGroups, []int64{3, 5, 9}) {
		t.Errorf("client groups = %v, want [3 5 9]", p.DeviceGroups)
	}
	if p := combinePermissions([]*Role{support, {ID: 3, IsAdmin: true}}, nil); !p.Admin || !p.AllDevices {
		t.Errorf("an administrator role must give everything: %+v", p)
	}
	if p := combinePermissions(nil, []int64{9}); p.Connect || len(p.DeviceGroups) != 0 {
		t.Errorf("no role must give nothing: %+v", p)
	}
}

func TestPlanSync(t *testing.T) {
	existing := []syncAccount{
		{ID: 1, GUID: "g1", DN: "cn=anna,ou=Users", Username: "anna", Name: "Anna", Email: "anna@x", Synced: true, LDAPRoles: []int64{7}},
		{ID: 2, GUID: "g2", Username: "bo", Name: "Bo", Email: "bo@x", Synced: true},                                          // left the directory
		{ID: 3, GUID: "g3", Username: "cia", Name: "Cia", Email: "cia@x", Synced: true, Disabled: true, DisabledBySync: true}, // came back
		{ID: 4, Username: "manual", Name: "Manual", Email: "m@x"},                                                             // created by an admin
		{ID: 5, Username: "gone-manual", Name: "Gone", Email: "g@x"},                                                          // not in the directory
	}
	found := []ldapUser{
		{GUID: "g1", DN: "cn=anna,ou=Users", Username: "anna", Name: "Anna Andersson", Email: "anna@x", Roles: []int64{7}},
		{GUID: "g3", Username: "cia", Name: "Cia", Email: "cia@x"},
		{GUID: "g4", DN: "cn=manual,ou=Users", Username: "manual", Name: "Manual", Email: "m@x", Roles: []int64{8}},
		{GUID: "g6", Username: "new", Name: "New", Email: "new@x"},
		{GUID: "g7", Username: "noname", Email: "n@x"},
	}
	now := time.Now()
	disableNow := missingPolicy{Action: missingDisable, Now: now}
	plan := planSync(existing, found, disableNow)
	if len(plan.Create) != 1 || plan.Create[0].Username != "new" {
		t.Errorf("create = %+v, want only new", plan.Create)
	}
	if len(plan.Disable) != 1 || plan.Disable[0].ID != 2 {
		t.Errorf("disable = %+v, want only the synced account that left (not the manual one)", plan.Disable)
	}
	if len(plan.Enable) != 1 || plan.Enable[0].ID != 3 {
		t.Errorf("enable = %+v, want the account that came back", plan.Enable)
	}
	updated := map[int64]bool{}
	for _, u := range plan.Update {
		updated[u.Account.ID] = true
	}
	if !updated[1] || !updated[4] || len(plan.Update) != 2 {
		t.Errorf("update = %v, want anna (renamed) and manual (linked, new LDAP role)", updated)
	}
	if len(plan.Skipped) != 1 {
		t.Errorf("skipped = %v, want the user without a name", plan.Skipped)
	}
	// An account whose directory entry lacks an attribute is skipped, not disabled.
	incomplete := planSync(existing[:1], []ldapUser{{GUID: "g1", DN: "cn=anna,ou=Users", Name: "Anna"}}, disableNow)
	if len(incomplete.Disable) != 0 || len(incomplete.Skipped) != 1 {
		t.Errorf("incomplete entry: disable %v skipped %v, want none disabled and one skipped", incomplete.Disable, incomplete.Skipped)
	}
	if empty := planSync(existing, nil, disableNow); len(empty.Disable) != 0 {
		t.Errorf("a directory that returned nobody must not disable anyone: %+v", empty.Disable)
	}
}

func TestPlanSyncGracePeriod(t *testing.T) {
	now := time.Now()
	days := func(n int) *time.Time { t := now.Add(-time.Duration(n) * 24 * time.Hour); return &t }
	existing := []syncAccount{
		{ID: 1, GUID: "here", Username: "here", Name: "Here", Email: "h@x", Synced: true, MissingSince: days(2)}, // came back
		{ID: 2, GUID: "new-gone", Username: "a", Synced: true},                                                   // first sync without it
		{ID: 3, GUID: "short", Username: "b", Synced: true, MissingSince: days(3)},
		{ID: 4, GUID: "long", Username: "c", Synced: true, MissingSince: days(10)},
	}
	found := []ldapUser{{GUID: "here", Username: "here", Name: "Here", Email: "h@x"}}
	ids := func(as []syncAccount) []int64 {
		out := []int64{}
		for _, a := range as {
			out = append(out, a.ID)
		}
		return out
	}
	week := 7 * 24 * time.Hour
	p := planSync(existing, found, missingPolicy{Action: missingDelete, Grace: week, Now: now})
	if !slices.Equal(ids(p.Missing), []int64{2}) || !slices.Equal(ids(p.Pending), []int64{2, 3}) ||
		!slices.Equal(ids(p.Delete), []int64{4}) || len(p.Disable) != 0 || !slices.Equal(ids(p.Returned), []int64{1}) {
		t.Errorf("delete after 7 days: missing %v pending %v delete %v disable %v returned %v",
			ids(p.Missing), ids(p.Pending), ids(p.Delete), ids(p.Disable), ids(p.Returned))
	}
	if p := planSync(existing, found, missingPolicy{Action: missingDisable, Grace: week, Now: now}); !slices.Equal(ids(p.Disable), []int64{4}) {
		t.Errorf("disable after 7 days: disable %v, want [4]", ids(p.Disable))
	}
	if p := planSync(existing, found, missingPolicy{Action: missingNothing, Now: now}); len(p.Disable)+len(p.Delete) != 0 || len(p.Pending) != 3 {
		t.Errorf("nothing: disable %v delete %v pending %v, want none, none, 3", ids(p.Disable), ids(p.Delete), ids(p.Pending))
	}
}

func TestSAMLMatchValue(t *testing.T) {
	attrs := map[string]string{"mail": "Anna@Example.org", "upn": "anna@corp.local"}
	first := func(names []string) string {
		for _, n := range names {
			if v := attrs[n]; v != "" {
				return v
			}
		}
		return ""
	}
	cfg := SAMLMethod{AttrEmail: "missing,mail"}
	for _, c := range []struct {
		claim, attr, want string
	}{
		{"", "email", "Anna@Example.org"}, // default: the e-mail attributes
		{"", "username", "nameid-value"},  // default: the NameID
		{"upn", "username", "anna@corp.local"},
		{"NameID", "email", "nameid-value"},
	} {
		cfg.MatchClaim = c.claim
		if got := samlMatchValue(cfg, c.attr, "nameid-value", first); got != c.want {
			t.Errorf("claim %q attr %s: got %q, want %q", c.claim, c.attr, got, c.want)
		}
	}
}
