package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// LDAP sync creates and maintains accounts from the directory: every user
// under the configured OUs, or the members of the configured groups. Roles
// whose directory groups (names or DNs) the user is in are given with source
// "ldap". A synced account the directory no longer has is marked missing; after
// the configured number of days it is disabled or deleted (or left alone),
// and a disabled one is enabled again when the user comes back. Accounts an
// administrator created are linked and get their LDAP roles, but the sync
// never disables or deletes them.

const (
	ldapSyncStatusKey = "ldap_sync_status"
	ldapSyncLock      = "hoppa-ldap-sync"
)

// normaliseSync cleans the sync settings; false when sync is on but has
// nowhere to look.
func normaliseSync(s *LDAPSync) bool {
	if s.Interval < 5 || s.Interval > 1440 {
		s.Interval = 60
	}
	if s.Mode != "groups" {
		s.Mode = "ous"
	}
	clean := func(in []string) []string {
		out := []string{}
		for _, v := range in {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
		return out
	}
	s.UserOUs, s.UserGroups = clean(s.UserOUs), clean(s.UserGroups)
	if s.LoginMethods = splitMethods(strings.Join(s.LoginMethods, ",")); len(s.LoginMethods) == 0 {
		s.LoginMethods = []string{methodLDAP}
	}
	if s.MissingAction != missingNothing && s.MissingAction != missingDelete {
		s.MissingAction = missingDisable
	}
	s.MissingDays = min(max(s.MissingDays, 0), 3650)
	if !s.Enabled {
		return true
	}
	return (s.Mode == "ous" && len(s.UserOUs) > 0) || (s.Mode == "groups" && len(s.UserGroups) > 0)
}

// What happens to a synced account the directory no longer has.
const (
	missingNothing = "none"
	missingDisable = "disable"
	missingDelete  = "delete"
)

// missingPolicy is when (after Grace) and how (Action) a missing account is handled.
type missingPolicy struct {
	Action string
	Grace  time.Duration
	Now    time.Time
}

// ldapUser is a directory user the sync found, with the roles it gives.
type ldapUser struct {
	GUID, DN, Username, Name, Email string
	Roles                           []int64
}

// syncAccount is an existing account as the planner sees it.
type syncAccount struct {
	ID                               int64
	GUID, DN, Username, Name, Email  string
	Synced, Disabled, DisabledBySync bool
	MissingSince                     *time.Time // first sync that did not find it
	LDAPRoles                        []int64
}

type syncUpdate struct {
	Account syncAccount
	User    ldapUser
}

type syncPlan struct {
	Create   []ldapUser
	Update   []syncUpdate
	Disable  []syncAccount
	Delete   []syncAccount
	Enable   []syncAccount
	Missing  []syncAccount // newly missing: marked now
	Pending  []syncAccount // missing, still within the grace period
	Returned []syncAccount // were missing, found again
	Skipped  []string      // directory users without username, name or e-mail
	Found    int
}

// planSync compares the directory with the accounts. It changes nothing.
func planSync(existing []syncAccount, found []ldapUser, policy missingPolicy) syncPlan {
	plan := syncPlan{Found: len(found)}
	byGUID, byDN, byUsername := map[string]int{}, map[string]int{}, map[string]int{}
	for i, a := range existing {
		if a.GUID != "" {
			byGUID[a.GUID] = i
		}
		if a.DN != "" {
			byDN[strings.ToLower(a.DN)] = i
		}
		if a.Username != "" {
			byUsername[a.Username] = i
		}
	}
	matched := map[int]bool{}
	for _, u := range found {
		i, ok := byGUID[u.GUID]
		if !ok || u.GUID == "" {
			if i, ok = byDN[strings.ToLower(u.DN)]; !ok && u.Username != "" {
				i, ok = byUsername[u.Username]
			}
		}
		// A user missing an attribute is neither created nor changed, but is
		// still in the directory: its account must not be disabled.
		if u.Username == "" || u.Name == "" || u.Email == "" {
			plan.Skipped = append(plan.Skipped, u.DN)
			if ok {
				matched[i] = true
				if existing[i].MissingSince != nil {
					plan.Returned = append(plan.Returned, existing[i])
				}
			}
			continue
		}
		if !ok {
			plan.Create = append(plan.Create, u)
			continue
		}
		matched[i] = true
		a := existing[i]
		if a.Synced && a.Disabled && a.DisabledBySync {
			plan.Enable = append(plan.Enable, a)
		}
		if a.MissingSince != nil {
			plan.Returned = append(plan.Returned, a)
		}
		changed := a.GUID != u.GUID || !strings.EqualFold(a.DN, u.DN) || !sameIDs(a.LDAPRoles, u.Roles)
		if a.Synced {
			changed = changed || a.Username != u.Username || a.Name != u.Name || !strings.EqualFold(a.Email, u.Email)
		}
		if changed {
			plan.Update = append(plan.Update, syncUpdate{Account: a, User: u})
		}
	}
	// Missing needs a directory that answered: with nothing found, nothing is missing.
	if plan.Found == 0 {
		return plan
	}
	for i, a := range existing {
		if !a.Synced || matched[i] {
			continue
		}
		since := policy.Now
		if a.MissingSince == nil {
			plan.Missing = append(plan.Missing, a)
		} else {
			since = *a.MissingSince
		}
		switch {
		case policy.Action == missingNothing, policy.Now.Sub(since) < policy.Grace:
			plan.Pending = append(plan.Pending, a)
		case policy.Action == missingDelete:
			plan.Delete = append(plan.Delete, a)
		case !a.Disabled:
			plan.Disable = append(plan.Disable, a)
		}
	}
	return plan
}

// policyFor is the missing-account policy of the sync settings at now.
func policyFor(s LDAPSync, now time.Time) missingPolicy {
	return missingPolicy{Action: s.MissingAction, Grace: time.Duration(s.MissingDays) * 24 * time.Hour, Now: now}
}

func sameIDs(a, b []int64) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// readDirectory returns the users the sync settings point at.
func readDirectory(m LDAPMethod, roles []*Role) ([]ldapUser, error) {
	conn, err := ldapConnect(m)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := ldapServiceBind(conn, m); err != nil {
		return nil, fmt.Errorf("service account bind: %w", err)
	}
	var entries []*ldap.Entry
	seen := map[string]bool{}
	add := func(e *ldap.Entry) {
		if k := strings.ToLower(e.DN); !seen[k] {
			seen[k] = true
			entries = append(entries, e)
		}
	}
	filter := strings.ReplaceAll(m.UserFilter, "{username}", "*")
	if m.Sync.Mode == "groups" {
		for _, g := range m.Sync.UserGroups {
			members, err := groupMembers(conn, m, g)
			if err != nil {
				return nil, err
			}
			for _, e := range members {
				add(e)
			}
		}
	} else {
		for _, ou := range m.Sync.UserOUs {
			res, err := conn.SearchWithPaging(ldap.NewSearchRequest(ou, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0,
				int(ldapTimeout.Seconds())*6, false, filter, userAttrs(m), nil), 500)
			if err != nil {
				return nil, fmt.Errorf("search %s: %w", ou, err)
			}
			for _, e := range res.Entries {
				add(e)
			}
		}
	}
	out := make([]ldapUser, 0, len(entries))
	for _, e := range entries {
		r := newLDAPResult(e, m)
		groups, err := ldapGroups(conn, m, e, r.Username)
		if err != nil {
			return nil, err
		}
		out = append(out, ldapUser{GUID: r.UUID, DN: e.DN, Username: r.Username, Name: r.Name,
			Email: strings.ToLower(r.Email), Roles: matchingRoles(roles, groups)})
	}
	return out, nil
}

// groupMembers reads a group's direct members (member, uniqueMember, or
// posixGroup memberUid) and returns those that match the user filter.
func groupMembers(conn *ldap.Conn, m LDAPMethod, groupDN string) ([]*ldap.Entry, error) {
	res, err := conn.Search(ldap.NewSearchRequest(groupDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1,
		int(ldapTimeout.Seconds()), false, "(objectClass=*)", []string{"member", "uniqueMember", "memberUid"}, nil))
	if err != nil {
		return nil, fmt.Errorf("group %s: %w", groupDN, err)
	}
	if len(res.Entries) == 0 {
		return nil, fmt.Errorf("group %s not found", groupDN)
	}
	g := res.Entries[0]
	filter := strings.ReplaceAll(m.UserFilter, "{username}", "*")
	var out []*ldap.Entry
	for _, dn := range append(g.GetAttributeValues("member"), g.GetAttributeValues("uniqueMember")...) {
		r, err := conn.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1,
			int(ldapTimeout.Seconds()), false, filter, userAttrs(m), nil))
		if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("member %s: %w", dn, err)
		}
		out = append(out, r.Entries...) // empty when the member is not a user (a nested group)
	}
	for _, uid := range g.GetAttributeValues("memberUid") {
		e, err := ldapFindUser(conn, m, uid)
		if errors.Is(err, errLDAPCredentials) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// syncAccounts loads the accounts the planner compares with.
func (db *DB) syncAccounts(ctx context.Context) ([]syncAccount, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(ldap_guid, ''), ldap_dn, COALESCE(username, ''), display_name, email,
		ldap_synced, disabled, disabled_by_sync, ldap_missing_since FROM users WHERE setup_account=0`)
	if err != nil {
		return nil, err
	}
	var out []syncAccount
	byID := map[int64]int{}
	for rows.Next() {
		var a syncAccount
		var missing sql.NullTime
		if err := rows.Scan(&a.ID, &a.GUID, &a.DN, &a.Username, &a.Name, &a.Email, &a.Synced, &a.Disabled, &a.DisabledBySync, &missing); err != nil {
			rows.Close()
			return nil, err
		}
		if missing.Valid {
			a.MissingSince = &missing.Time
		}
		a.LDAPRoles = []int64{}
		byID[a.ID] = len(out)
		out = append(out, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rr, err := db.QueryContext(ctx, `SELECT user_id, role_id FROM user_roles WHERE source=?`, roleLDAP)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	for rr.Next() {
		var uid, rid int64
		if err := rr.Scan(&uid, &rid); err != nil {
			return nil, err
		}
		if i, ok := byID[uid]; ok {
			out[i].LDAPRoles = append(out[i].LDAPRoles, rid)
		}
	}
	return out, rr.Err()
}

// SyncStatus is the result of the last sync, shown in Administration.
type SyncStatus struct {
	At       time.Time `json:"at"`
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Found    int       `json:"found"`
	Created  int       `json:"created"`
	Updated  int       `json:"updated"`
	Disabled int       `json:"disabled"`
	Deleted  int       `json:"deleted"`
	Enabled  int       `json:"enabled"`
	Missing  int       `json:"missing"` // not in the directory, within the grace period or left alone
	Skipped  int       `json:"skipped"`
	Problems []string  `json:"problems,omitempty"`
}

func (db *DB) syncStatus(ctx context.Context) (*SyncStatus, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, ldapSyncStatusKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st SyncStatus
	return &st, json.Unmarshal([]byte(raw), &st)
}

func (db *DB) saveSyncStatus(ctx context.Context, st SyncStatus) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO settings (name, value, updated_at) VALUES (?,?,UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE value=VALUES(value), updated_at=VALUES(updated_at)`, ldapSyncStatusKey, string(raw))
	return err
}

// planFor reads the directory and plans the sync with the given settings.
func (a *Auth) planFor(ctx context.Context, m LDAPMethod) (syncPlan, error) {
	roles, err := a.db.ListRoles(ctx)
	if err != nil {
		return syncPlan{}, err
	}
	found, err := readDirectory(m, roles)
	if err != nil {
		return syncPlan{}, err
	}
	existing, err := a.db.syncAccounts(ctx)
	if err != nil {
		return syncPlan{}, err
	}
	return planSync(existing, found, policyFor(m.Sync, time.Now().UTC())), nil
}

// runSync runs one sync with the saved settings, unless another node is
// running one. It records the result.
func (a *Auth) runSync(ctx context.Context) (SyncStatus, error) {
	conn, err := a.db.Conn(ctx)
	if err != nil {
		return SyncStatus{}, err
	}
	defer conn.Close()
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, 0)`, ldapSyncLock).Scan(&got); err != nil {
		return SyncStatus{}, err
	}
	if got.Int64 != 1 {
		return SyncStatus{}, errSyncRunning
	}
	defer conn.ExecContext(context.Background(), `SELECT RELEASE_LOCK(?)`, ldapSyncLock)

	st := SyncStatus{At: time.Now().UTC()}
	m := a.settings(ctx).LDAP
	plan, err := a.planFor(ctx, m)
	if err != nil {
		st.Error = err.Error()
	} else {
		st = a.applySync(ctx, m.Sync, plan)
	}
	if err := a.db.saveSyncStatus(ctx, st); err != nil {
		log.Printf("LDAP sync status: %v", err)
	}
	log.Printf("LDAP sync: found %d, created %d, updated %d, disabled %d, deleted %d, enabled %d, missing %d, skipped %d%s",
		st.Found, st.Created, st.Updated, st.Disabled, st.Deleted, st.Enabled, st.Missing, st.Skipped,
		map[bool]string{true: "", false: " - " + st.Error}[st.OK])
	return st, nil
}

var errSyncRunning = errors.New("a sync is already running")

// applySync carries a plan out; a change that fails is reported and skipped.
func (a *Auth) applySync(ctx context.Context, cfg LDAPSync, plan syncPlan) SyncStatus {
	st := SyncStatus{At: time.Now().UTC(), OK: true, Found: plan.Found, Skipped: len(plan.Skipped)}
	problem := func(what string, err error) {
		st.Problems = append(st.Problems, what+": "+err.Error())
	}
	for _, dn := range plan.Skipped {
		if len(st.Problems) < 50 {
			st.Problems = append(st.Problems, dn+": no username, name or e-mail")
		}
	}
	for _, u := range plan.Create {
		err := a.inTx(ctx, func(tx *sql.Tx) error {
			id, err := a.db.createAccount(ctx, tx, accountInput{Username: u.Username, Name: u.Name, Email: u.Email,
				Methods: cfg.LoginMethods}, &ldapLink{GUID: u.GUID, DN: u.DN})
			if err != nil {
				return err
			}
			return replaceRoles(ctx, tx, id, roleLDAP, u.Roles)
		})
		if err != nil {
			problem(u.Username, err)
			continue
		}
		st.Created++
	}
	for _, c := range plan.Update {
		err := a.inTx(ctx, func(tx *sql.Tx) error {
			var guid any
			if c.User.GUID != "" {
				guid = c.User.GUID
			}
			if c.Account.Synced {
				if taken, err := emailTaken(ctx, tx, c.User.Email, c.Account.ID); err != nil || taken {
					if err == nil {
						err = errEmailTaken
					}
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE users SET ldap_guid=?, ldap_dn=?, username=?, display_name=?, email=? WHERE id=?`,
					guid, trunc(c.User.DN, 512), c.User.Username, trunc(c.User.Name, 255), trunc(c.User.Email, 255), c.Account.ID); err != nil {
					return err
				}
			} else if _, err := tx.ExecContext(ctx, `UPDATE users SET ldap_guid=?, ldap_dn=? WHERE id=?`,
				guid, trunc(c.User.DN, 512), c.Account.ID); err != nil {
				return err
			}
			return replaceRoles(ctx, tx, c.Account.ID, roleLDAP, c.User.Roles)
		})
		if err != nil {
			problem(c.User.Username, err)
			continue
		}
		st.Updated++
	}
	for _, acc := range plan.Disable {
		err := a.inTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled=1, disabled_by_sync=1 WHERE id=?`, acc.ID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=?`, acc.ID)
			return err
		})
		if err != nil {
			problem(acc.Username, err)
			continue
		}
		st.Disabled++
	}
	for _, acc := range plan.Missing {
		if _, err := a.db.ExecContext(ctx, `UPDATE users SET ldap_missing_since=UTC_TIMESTAMP() WHERE id=? AND ldap_missing_since IS NULL`, acc.ID); err != nil {
			problem(acc.Username, err)
		}
	}
	for _, acc := range plan.Returned {
		if _, err := a.db.ExecContext(ctx, `UPDATE users SET ldap_missing_since=NULL WHERE id=?`, acc.ID); err != nil {
			problem(acc.Username, err)
		}
	}
	for _, acc := range plan.Delete {
		if _, err := a.db.ExecContext(ctx, `DELETE FROM users WHERE id=? AND ldap_synced=1`, acc.ID); err != nil {
			problem(acc.Username, err)
			continue
		}
		log.Printf("LDAP sync: deleted %q, no longer in the directory", acc.Username)
		st.Deleted++
	}
	// Still missing and kept: within the grace period, or the action is "nothing".
	st.Missing = len(plan.Pending)
	for _, acc := range plan.Enable {
		if _, err := a.db.ExecContext(ctx, `UPDATE users SET disabled=0, disabled_by_sync=0 WHERE id=? AND disabled_by_sync=1`, acc.ID); err != nil {
			problem(acc.Username, err)
			continue
		}
		st.Enabled++
	}
	if len(st.Problems) > 50 {
		st.Problems = st.Problems[:50]
	}
	if plan.Found == 0 {
		st.OK, st.Error = false, "the directory returned no users; nothing was disabled"
	}
	return st
}

func (a *Auth) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// syncLoop runs the sync when it is due. The last run is read from the
// database, so in a cluster the nodes share one schedule.
func (a *Auth) syncLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m := a.settings(ctx).LDAP
		if !m.Enabled || !m.Sync.Enabled {
			continue
		}
		last, err := a.db.syncStatus(ctx)
		if err != nil {
			log.Printf("LDAP sync status: %v", err)
			continue
		}
		if last != nil && time.Since(last.At) < time.Duration(m.Sync.Interval)*time.Minute {
			continue
		}
		if _, err := a.runSync(ctx); err != nil && !errors.Is(err, errSyncRunning) {
			log.Printf("LDAP sync: %v", err)
		}
	}
}

// syncChange is one line of a preview.
type syncChange struct {
	Action   string `json:"action"` // create, update, disable, delete, enable, missing, skip
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Roles    int    `json:"roles"`
	Days     int    `json:"days,omitempty"` // missing: days until it is disabled or deleted
}

// HandleSyncPreview shows what a sync with the posted settings would do.
func (a *Auth) HandleSyncPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LDAP LDAPMethod `json:"ldap"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	m := in.LDAP
	if m.BindPassword == "" {
		m.BindPassword = a.settings(r.Context()).LDAP.BindPassword
	}
	if m.UsernameAttr == "" {
		m.UsernameAttr = "uid"
	}
	m.Sync.Enabled = true
	if !normaliseSync(&m.Sync) {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.syncIncomplete"))
		return
	}
	plan, err := a.planFor(r.Context(), m)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	changes := []syncChange{}
	addChange := func(c syncChange) {
		if len(changes) < 50 {
			changes = append(changes, c)
		}
	}
	for _, u := range plan.Create {
		addChange(syncChange{Action: "create", Username: u.Username, Name: u.Name, Email: u.Email, Roles: len(u.Roles)})
	}
	for _, c := range plan.Update {
		addChange(syncChange{Action: "update", Username: c.User.Username, Name: c.User.Name, Email: c.User.Email, Roles: len(c.User.Roles)})
	}
	for _, acc := range plan.Disable {
		addChange(syncChange{Action: "disable", Username: acc.Username, Name: acc.Name, Email: acc.Email})
	}
	for _, acc := range plan.Delete {
		addChange(syncChange{Action: "delete", Username: acc.Username, Name: acc.Name, Email: acc.Email})
	}
	now := time.Now().UTC()
	for _, acc := range plan.Pending {
		c := syncChange{Action: "missing", Username: acc.Username, Name: acc.Name, Email: acc.Email}
		if m.Sync.MissingAction != missingNothing {
			since := now
			if acc.MissingSince != nil {
				since = *acc.MissingSince
			}
			c.Days = int(math.Ceil(since.Add(time.Duration(m.Sync.MissingDays)*24*time.Hour).Sub(now).Hours() / 24))
		}
		addChange(c)
	}
	for _, acc := range plan.Enable {
		addChange(syncChange{Action: "enable", Username: acc.Username, Name: acc.Name, Email: acc.Email})
	}
	for _, dn := range plan.Skipped {
		addChange(syncChange{Action: "skip", Name: dn})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "found": plan.Found, "create": len(plan.Create), "update": len(plan.Update),
		"disable": len(plan.Disable), "delete": len(plan.Delete), "enable": len(plan.Enable), "missing": len(plan.Pending),
		"skip": len(plan.Skipped), "changes": changes,
	})
}

// HandleSyncNow runs a sync with the saved settings.
func (a *Auth) HandleSyncNow(w http.ResponseWriter, r *http.Request) {
	m := a.settings(r.Context()).LDAP
	if !m.Enabled || !m.Sync.Enabled {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.syncOff"))
		return
	}
	st, err := a.runSync(r.Context())
	if errors.Is(err, errSyncRunning) {
		writeError(w, http.StatusConflict, tr(r, "authSettings.syncRunning"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, tr(r, "request.internal"))
		log.Printf("LDAP sync: %v", err)
		return
	}
	log.Printf("LDAP sync started by %s", UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, st)
}
