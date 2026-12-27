package core

import "testing"

func TestRoleMatchesGroupNamesAndIDs(t *testing.T) {
	r := Role{IDPGroups: "GG_Remote_IT, 0f4c7d2a-1111-2222-3333-444455556666"}
	cases := []struct {
		groups []string
		want   bool
	}{
		{[]string{"gg_remote_it"}, true},                                  // case-insensitive name
		{[]string{"Other", "0F4C7D2A-1111-2222-3333-444455556666"}, true}, // Entra object ID
		{[]string{"GG_Remote_VoO"}, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := r.matches(c.groups); got != c.want {
			t.Errorf("matches(%v) = %v, want %v", c.groups, got, c.want)
		}
	}
	if (&Role{}).matches([]string{""}) {
		t.Error("a role without groups must not match")
	}
}

func TestRoleMatchesGroupDNs(t *testing.T) {
	r := Role{IDPGroups: "cn=Developers,ou=Groups,dc=example,dc=local; GG_IT, GG_Ops\ncn=Ops,ou=Groups,dc=example,dc=local"}
	for _, g := range []string{"CN=Developers,OU=Groups,DC=example,DC=local", "gg_ops", "cn=Ops,ou=Groups,dc=example,dc=local"} {
		if !r.matches([]string{g}) {
			t.Errorf("%q should match", g)
		}
	}
	if r.matches([]string{"cn=Developers"}) {
		t.Error("a DN must not match one of its parts")
	}
}

func TestCanSeeRespectsClientGroups(t *testing.T) {
	g1, g2 := int64(1), int64(2)
	u := &User{Perm: Permissions{DeviceGroups: []int64{g1}}}
	if !u.CanSee(&g1) || u.CanSee(&g2) || u.CanSee(nil) {
		t.Fatal("a VoO technician must only see devices in their client groups")
	}
	u.Perm.AllDevices = true
	if !u.CanSee(nil) || !u.CanSee(&g2) {
		t.Fatal("all_devices must see every device, also those without a group")
	}
}
