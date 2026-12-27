package core

import (
	"net/url"
	"testing"
)

func testDevices() []*Device {
	g := int64(7)
	return []*Device{
		{ID: "100000001", Hostname: "ÖSTER-PC"},
		{ID: "100000002", Hostname: "ÅKER-PC", Online: true},
		{ID: "100000003", Hostname: "ÄNG-PC", Online: true, GroupID: &g, Favorite: true},
		{ID: "100000004", Hostname: "BERG-PC", User: "CORP\\anna"},
		{ID: "100000005", Hostname: "ZETA-PC"},
	}
}

func names(p DevicePage) []string {
	out := []string{}
	for _, d := range p.Devices {
		out = append(out, d.Hostname)
	}
	return out
}

func TestPageDevicesSortsOnlineFirstInSwedishOrderAndPages(t *testing.T) {
	p := pageDevices(testDevices(), url.Values{"limit": {"3"}})
	if got := names(p); len(got) != 3 || got[0] != "ÅKER-PC" || got[1] != "ÄNG-PC" || got[2] != "BERG-PC" {
		t.Fatalf("page 1 = %v", got)
	}
	if p.Total != 5 || p.Online != 2 {
		t.Fatalf("total %d online %d", p.Total, p.Online)
	}
	p = pageDevices(testDevices(), url.Values{"limit": {"3"}, "offset": {"3"}})
	if got := names(p); len(got) != 2 || got[0] != "ZETA-PC" || got[1] != "ÖSTER-PC" {
		t.Fatalf("page 2 = %v", got)
	}
}

func TestPageDevicesFilters(t *testing.T) {
	cases := []struct {
		q    url.Values
		want string
	}{
		{url.Values{"q": {"anna"}}, "BERG-PC"},
		{url.Values{"q": {"100 000 005"}}, "ZETA-PC"},
		{url.Values{"favorites": {"1"}}, "ÄNG-PC"},
		{url.Values{"group": {"7"}}, "ÄNG-PC"},
		{url.Values{"online": {"1"}, "q": {"åker"}}, "ÅKER-PC"},
	}
	for _, c := range cases {
		p := pageDevices(testDevices(), c.q)
		if got := names(p); len(got) != 1 || got[0] != c.want || p.Total != 1 {
			t.Errorf("%v: got %v (total %d), want %s", c.q, got, p.Total, c.want)
		}
	}
	if p := pageDevices(testDevices(), url.Values{"group": {"none"}}); p.Total != 4 {
		t.Errorf("group=none total %d, want 4", p.Total)
	}
}
