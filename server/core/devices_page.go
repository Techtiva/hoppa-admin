package core

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// DevicePage is one page of the address book.
type DevicePage struct {
	Devices []*Device `json:"devices"`
	Total   int       `json:"total"`  // devices matching the filter
	Online  int       `json:"online"` // visible devices online now, unfiltered
}

const maxDevicePage = 200

// pageDevices filters, sorts and pages the devices the technician may see.
// Query: q (search), group ("" all, "none", or an ID), online=1, favorites=1,
// limit, offset. Online status lives in memory, so this runs on the loaded
// list rather than in SQL; at a few thousand devices that costs well under a
// millisecond.
func pageDevices(devs []*Device, q url.Values) DevicePage {
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > maxDevicePage {
		limit = 30
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	searchDigits := strings.ReplaceAll(search, " ", "")
	if digitsOnly(searchDigits) != searchDigits {
		searchDigits = ""
	}
	group := q.Get("group")
	onlineOnly := q.Get("online") == "1"
	favoritesOnly := q.Get("favorites") == "1"

	page := DevicePage{Devices: []*Device{}}
	var matched []*Device
	for _, d := range devs {
		if d.Online {
			page.Online++
		}
		switch {
		case onlineOnly && !d.Online, favoritesOnly && !d.Favorite:
			continue
		case group == "none" && d.GroupID != nil:
			continue
		case group != "" && group != "none" && (d.GroupID == nil || strconv.FormatInt(*d.GroupID, 10) != group):
			continue
		}
		if search != "" && !deviceMatches(d, search, searchDigits) {
			continue
		}
		matched = append(matched, d)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		if a.Online != b.Online {
			return a.Online
		}
		if ka, kb := sortKey(displayName(a)), sortKey(displayName(b)); ka != kb {
			return ka < kb
		}
		return a.ID < b.ID
	})
	page.Total = len(matched)
	if offset < len(matched) {
		page.Devices = matched[offset:min(offset+limit, len(matched))]
	}
	return page
}

func deviceMatches(d *Device, search, digits string) bool {
	if digits != "" && strings.Contains(d.ID, digits) {
		return true
	}
	for _, v := range []string{d.Alias, d.Hostname, d.User, d.LocalIP, d.RemoteIP, d.Notes, d.OS, d.GroupName} {
		if strings.Contains(strings.ToLower(v), search) {
			return true
		}
	}
	return false
}

func displayName(d *Device) string {
	if d.Alias != "" {
		return d.Alias
	}
	if d.Hostname != "" {
		return d.Hostname
	}
	return d.ID
}

// sortKey orders names as Swedish does: å, ä, ö after z, in that order.
var swedishOrder = strings.NewReplacer("å", "{1", "ä", "{2", "ö", "{3")

func sortKey(s string) string { return swedishOrder.Replace(strings.ToLower(s)) }
