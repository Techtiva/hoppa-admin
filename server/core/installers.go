package core

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"hoppa-admin/libs/proto"
)

// Client installers (Administration > Clients): an installer profile is an
// agent configuration with its own enrollment token and target client group.
// The server builds the installer from an uploaded agent release bundle:
// the EXE is the agent with the configuration appended (proto.EmbedConfig);
// the MSI is built with wixl from the bundle's .wxs, with the configuration
// as a hidden property.

// AgentOptions are the agent settings an installer writes.
type AgentOptions struct {
	PINLength int    `json:"pin_length"` // 4-8; 0 = the agent's default
	KeepPIN   bool   `json:"keep_pin"`
	FPS       int    `json:"fps"`    // 0 = the agent's default
	CAPEM     string `json:"ca_pem"` // trust only this CA for the server's TLS; empty = the system store
}

// InstallerProfile is one installer configuration.
type InstallerProfile struct {
	ID             int64        `json:"id"`
	Name           string       `json:"name"`
	OS             string       `json:"os"`
	ServerURL      string       `json:"server_url"`
	GroupID        *int64       `json:"group_id"`
	GroupName      string       `json:"group_name"`
	TokenHint      string       `json:"token_hint"` // the token's last characters
	TokenExpiresAt *time.Time   `json:"token_expires_at"`
	Revoked        bool         `json:"revoked"`
	Uses           int          `json:"uses"`
	LastUsedAt     *time.Time   `json:"last_used_at"`
	Options        AgentOptions `json:"options"`
	CreatedAt      time.Time    `json:"created_at"`
}

const installerCols = `p.id, p.name, p.os, p.server_url, p.group_id, COALESCE(g.name, ''), p.token_enc, p.token_expires_at,
	p.revoked, p.uses, p.last_used_at, p.options, p.created_at`

func (s *Server) scanInstaller(row interface{ Scan(...any) error }) (*InstallerProfile, string, error) {
	var p InstallerProfile
	var gid sql.NullInt64
	var expires, used sql.NullTime
	var tokenEnc, opts string
	if err := row.Scan(&p.ID, &p.Name, &p.OS, &p.ServerURL, &gid, &p.GroupName, &tokenEnc, &expires, &p.Revoked, &p.Uses,
		&used, &opts, &p.CreatedAt); err != nil {
		return nil, "", err
	}
	if gid.Valid {
		p.GroupID = &gid.Int64
	}
	if expires.Valid {
		p.TokenExpiresAt = &expires.Time
	}
	if used.Valid {
		p.LastUsedAt = &used.Time
	}
	_ = json.Unmarshal([]byte(opts), &p.Options)
	token, err := decryptSecret(s.sys.key, tokenEnc)
	if err != nil {
		return nil, "", err
	}
	if len(token) > 4 {
		p.TokenHint = token[len(token)-4:]
	}
	return &p, token, nil
}

func (s *Server) installer(ctx context.Context, id int64) (*InstallerProfile, string, error) {
	return s.scanInstaller(s.db.QueryRowContext(ctx, `SELECT `+installerCols+`
		FROM installer_profiles p LEFT JOIN device_groups g ON g.id = p.group_id WHERE p.id=?`, id))
}

// enrollment checks the key an agent registers with: the shared ENROLL_KEY
// (while allowed) or an installer's token. It returns the client group the
// new device goes to.
func (s *Server) enrollment(ctx context.Context, key string, sys SystemSettings) (groupID *int64, ok bool, err error) {
	if key == "" {
		return nil, false, nil
	}
	if shared := s.enrollKey(sys); sys.EnrollKeyAllowed && shared != "" && constantTimeEqual(key, shared) {
		return nil, true, nil
	}
	var id int64
	var gid sql.NullInt64
	err = s.db.QueryRowContext(ctx, `SELECT id, group_id FROM installer_profiles WHERE token_hash=? AND revoked=0
		AND (token_expires_at IS NULL OR token_expires_at > UTC_TIMESTAMP())`, hashToken(key)).Scan(&id, &gid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE installer_profiles SET uses=uses+1, last_used_at=UTC_TIMESTAMP() WHERE id=?`, id); err != nil {
		return nil, false, err
	}
	if gid.Valid {
		groupID = &gid.Int64
	}
	return groupID, true, nil
}

func newEnrollToken() string { return "hpi_" + randToken(24) }

type installerInput struct {
	Name           string       `json:"name"`
	ServerURL      string       `json:"server_url"`
	GroupID        *int64       `json:"group_id"`
	TokenExpiresAt *time.Time   `json:"token_expires_at"`
	Revoked        bool         `json:"revoked"`
	Options        AgentOptions `json:"options"`
}

// check validates the form; it writes the error response itself.
func (in *installerInput) check(w http.ResponseWriter, r *http.Request, defaultURL string) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.ServerURL = strings.TrimRight(strings.TrimSpace(in.ServerURL), "/"); in.ServerURL == "" {
		in.ServerURL = defaultURL
	}
	o := &in.Options
	o.CAPEM = strings.TrimSpace(o.CAPEM)
	switch {
	case in.Name == "" || len(in.Name) > 128:
		writeError(w, http.StatusBadRequest, tr(r, "installer.nameRequired"))
	case !validURL(in.ServerURL):
		writeError(w, http.StatusBadRequest, tr(r, "system.badBaseURL", "url", in.ServerURL))
	case o.PINLength != 0 && (o.PINLength < 4 || o.PINLength > 8), o.FPS < 0 || o.FPS > 60:
		writeError(w, http.StatusBadRequest, tr(r, "installer.badOptions"))
	case o.CAPEM != "" && !validCAPEM(o.CAPEM):
		writeError(w, http.StatusBadRequest, tr(r, "installer.badCA"))
	default:
		return true
	}
	return false
}

func validCAPEM(s string) bool {
	return strings.Contains(s, "-----BEGIN CERTIFICATE-----") && len(s) < 64<<10
}

func (s *Server) handleListInstallers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT `+installerCols+`
		FROM installer_profiles p LEFT JOIN device_groups g ON g.id = p.group_id ORDER BY p.name`)
	if err != nil {
		s.internalError(w, "list installers", err)
		return
	}
	defer rows.Close()
	out := []*InstallerProfile{}
	for rows.Next() {
		p, _, err := s.scanInstaller(rows)
		if err != nil {
			s.internalError(w, "list installers", err)
			return
		}
		out = append(out, p)
	}
	rel, err := s.db.latestRelease(r.Context())
	if err != nil {
		s.internalError(w, "agent release", err)
		return
	}
	_, msiErr := exec.LookPath("wixl")
	writeJSON(w, http.StatusOK, map[string]any{
		"profiles": out, "release": rel, "msi": msiErr == nil, "default_server_url": s.cfg.PublicURL.String(),
	})
}

func (s *Server) handleSaveInstaller(w http.ResponseWriter, r *http.Request) {
	var in installerInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if !in.check(w, r, s.cfg.PublicURL.String()) {
		return
	}
	opts, _ := json.Marshal(in.Options)
	var err error
	id, isUpdate := pathID(r)
	if isUpdate {
		_, err = s.db.ExecContext(r.Context(), `UPDATE installer_profiles SET name=?, server_url=?, group_id=?, token_expires_at=?,
			revoked=?, options=?, updated_at=UTC_TIMESTAMP() WHERE id=?`, in.Name, in.ServerURL, in.GroupID, in.TokenExpiresAt,
			in.Revoked, string(opts), id)
	} else {
		token := newEnrollToken()
		var enc string
		if enc, err = encryptSecret(s.sys.key, token); err == nil {
			var res sql.Result
			res, err = s.db.ExecContext(r.Context(), `INSERT INTO installer_profiles (name, os, server_url, group_id, token_enc, token_hash,
				token_expires_at, options, created_at, updated_at) VALUES (?,'windows',?,?,?,?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
				in.Name, in.ServerURL, in.GroupID, enc, hashToken(token), in.TokenExpiresAt, string(opts))
			if err == nil {
				id, err = res.LastInsertId()
			}
		}
	}
	if err != nil {
		s.accountError(w, r, "save installer", err)
		return
	}
	s.installerCache.forget(id)
	log.Printf("installer %q saved by %s", in.Name, UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// handleNewInstallerToken replaces the enrollment token; installers
// downloaded before stop working for new registrations.
func (s *Server) handleNewInstallerToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	token := newEnrollToken()
	enc, err := encryptSecret(s.sys.key, token)
	if !ok || err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE installer_profiles SET token_enc=?, token_hash=?, uses=0, last_used_at=NULL,
		updated_at=UTC_TIMESTAMP() WHERE id=?`, enc, hashToken(token), id); err != nil {
		s.internalError(w, "new installer token", err)
		return
	}
	s.installerCache.forget(id)
	log.Printf("enrollment token of installer %d replaced by %s", id, UserFrom(r.Context()).Label())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteInstaller(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM installer_profiles WHERE id=?`, id); err != nil {
		s.internalError(w, "delete installer", err)
		return
	}
	s.installerCache.forget(id)
	w.WriteHeader(http.StatusNoContent)
}

// ---- agent release bundles ---------------------------------------------------

// ReleaseManifest is manifest.json in an agent release bundle (build.ps1 -Bundle).
type ReleaseManifest struct {
	Version     string `json:"version"`
	Product     string `json:"product"`
	AgentExe    string `json:"agent_exe"`
	AppExe      string `json:"app_exe"`
	UpgradeCode string `json:"upgrade_code"`
	Wxs         string `json:"wxs"` // MSI recipe; empty: no MSI
}

// AgentRelease is a stored bundle.
type AgentRelease struct {
	ID         int64           `json:"id"`
	Manifest   ReleaseManifest `json:"manifest"`
	UploadedAt time.Time       `json:"uploaded_at"`
	UploadedBy string          `json:"uploaded_by"`
}

const (
	maxBundle   = 300 << 20
	chunkSize   = 1 << 20 // stays far below MariaDB's max_allowed_packet
	bundleNames = `^[A-Za-z0-9._-]{1,100}$`
)

var bundleNameRe = regexp.MustCompile(bundleNames)

func (db *DB) latestRelease(ctx context.Context) (*AgentRelease, error) {
	var rel AgentRelease
	var manifest string
	err := db.QueryRowContext(ctx, `SELECT id, manifest, uploaded_at, uploaded_by FROM agent_releases ORDER BY id DESC LIMIT 1`).
		Scan(&rel.ID, &manifest, &rel.UploadedAt, &rel.UploadedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rel, json.Unmarshal([]byte(manifest), &rel.Manifest)
}

// readBundle checks a release bundle and returns its manifest and files.
func readBundle(data []byte) (ReleaseManifest, map[string][]byte, error) {
	var m ReleaseManifest
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return m, nil, fmt.Errorf("not a zip file: %w", err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.Base(f.Name)
		if !bundleNameRe.MatchString(name) || f.UncompressedSize64 > maxBundle {
			return m, nil, fmt.Errorf("unexpected file %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return m, nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxBundle))
		rc.Close()
		if err != nil {
			return m, nil, err
		}
		files[name] = b
	}
	raw, ok := files["manifest.json"]
	if !ok {
		return m, nil, errors.New("manifest.json is missing")
	}
	// Windows PowerShell writes a byte order mark.
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &m); err != nil {
		return m, nil, fmt.Errorf("manifest.json: %w", err)
	}
	if m.Version == "" || m.AgentExe == "" || files[m.AgentExe] == nil || (m.AppExe != "" && files[m.AppExe] == nil) {
		return m, nil, errors.New("manifest.json does not match the files in the bundle")
	}
	if !bytes.HasPrefix(files[m.AgentExe], []byte("MZ")) {
		return m, nil, fmt.Errorf("%s is not a Windows program", m.AgentExe)
	}
	if m.Wxs != "" && files[m.Wxs] == nil {
		m.Wxs = ""
	}
	return m, files, nil
}

// handleUploadRelease stores an agent release bundle (the zip as the body).
func (s *Server) handleUploadRelease(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBundle+1))
	if err != nil || len(data) > maxBundle {
		writeError(w, http.StatusRequestEntityTooLarge, tr(r, "installer.bundleTooLarge"))
		return
	}
	m, files, err := readBundle(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "installer.badBundle", "error", err.Error()))
		return
	}
	manifest, _ := json.Marshal(m)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.internalError(w, "upload release", err)
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), `INSERT INTO agent_releases (version, manifest, uploaded_at, uploaded_by) VALUES (?,?,UTC_TIMESTAMP(),?)`,
		trunc(m.Version, 32), string(manifest), trunc(UserFrom(r.Context()).Label(), 255))
	var id int64
	if err == nil {
		id, err = res.LastInsertId()
	}
	for name, b := range files {
		for i := 0; err == nil && (i*chunkSize < len(b) || i == 0); i++ {
			_, err = tx.ExecContext(r.Context(), `INSERT INTO agent_release_files (release_id, name, chunk, data) VALUES (?,?,?,?)`,
				id, name, i, b[i*chunkSize:min((i+1)*chunkSize, len(b))])
		}
	}
	// Keep the previous release as well, in case the new one has to be undone; older ones go.
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM agent_releases WHERE id < (SELECT id FROM (SELECT id FROM agent_releases
			ORDER BY id DESC LIMIT 1 OFFSET 1) prev)`)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.internalError(w, "upload release", err)
		return
	}
	s.installerCache.clear()
	log.Printf("agent release %s (%s) uploaded by %s", m.Version, m.Product, UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, m)
}

func (db *DB) releaseFile(ctx context.Context, releaseID int64, name string) ([]byte, error) {
	rows, err := db.QueryContext(ctx, `SELECT data FROM agent_release_files WHERE release_id=? AND name=? ORDER BY chunk`, releaseID, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []byte
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	if out == nil {
		return nil, fmt.Errorf("%s is not in the release", name)
	}
	return out, rows.Err()
}

// ---- downloads ---------------------------------------------------------------

// installerCache keeps built installers per (release, profile, type): MSIs
// take a moment to build and are downloaded more than once.
type installerCache struct {
	mu    sync.Mutex
	items map[string][]byte
}

func (c *installerCache) get(key string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[key]
}

func (c *installerCache) put(key string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil || len(c.items) > 20 {
		c.items = map[string][]byte{}
	}
	c.items[key] = b
}

func (c *installerCache) forget(profileID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.items {
		if strings.Contains(k, fmt.Sprintf("/%d/", profileID)) {
			delete(c.items, k)
		}
	}
}

func (c *installerCache) clear() {
	c.mu.Lock()
	c.items = nil
	c.mu.Unlock()
}

// agentConfig is what the installer writes into the agent's config.json.
func agentConfig(p *InstallerProfile, token string) []byte {
	cfg := map[string]any{"server_url": p.ServerURL, "enroll_key": token}
	if p.Options.PINLength != 0 {
		cfg["pin_length"] = p.Options.PINLength
	}
	if p.Options.KeepPIN {
		cfg["keep_pin"] = true
	}
	if p.Options.FPS != 0 {
		cfg["fps"] = p.Options.FPS
	}
	if p.Options.CAPEM != "" {
		cfg["ca_pem"] = p.Options.CAPEM
	}
	b, _ := json.Marshal(cfg)
	return b
}

func fileSlug(s string) string {
	s = strings.Trim(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		return "installer"
	}
	return s
}

// handleDownloadInstaller builds the EXE or MSI for a profile.
func (s *Server) handleDownloadInstaller(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	kind := r.URL.Query().Get("type")
	if !ok || (kind != "exe" && kind != "msi") {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	p, token, err := s.installer(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, "installer", err)
		return
	}
	rel, err := s.db.latestRelease(r.Context())
	if err != nil {
		s.internalError(w, "agent release", err)
		return
	}
	if rel == nil {
		writeError(w, http.StatusConflict, tr(r, "installer.noRelease"))
		return
	}
	base := strings.TrimSuffix(rel.Manifest.AgentExe, ".exe") + "-" + fileSlug(p.Name)
	key := fmt.Sprintf("%d/%d/%s/%s", rel.ID, p.ID, kind, hashToken(string(agentConfig(p, token))))
	out := s.installerCache.get(key)
	if out == nil {
		if kind == "exe" {
			var exe []byte
			if exe, err = s.db.releaseFile(r.Context(), rel.ID, rel.Manifest.AgentExe); err == nil {
				out = proto.EmbedConfig(exe, agentConfig(p, token))
			}
		} else {
			out, err = s.buildMSI(r.Context(), rel, agentConfig(p, token))
		}
		if errors.Is(err, errNoMSI) {
			writeError(w, http.StatusNotImplemented, tr(r, "installer.noMSI"))
			return
		}
		if err != nil {
			s.internalError(w, "build installer", err)
			return
		}
		s.installerCache.put(key, out)
	}
	name := base + "." + kind
	if kind == "msi" {
		name = base + "-" + rel.Manifest.Version + ".msi"
	}
	log.Printf("%s installer %q (%s) downloaded by %s", kind, p.Name, rel.Manifest.Version, UserFrom(r.Context()).Label())
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(out)
}

var errNoMSI = errors.New("MSI building needs wixl (msitools) and a release with an MSI recipe")

// buildMSI runs wixl on the release's MSI recipe with the configuration as
// the hidden HOPPACONFIG property.
func (s *Server) buildMSI(ctx context.Context, rel *AgentRelease, config []byte) ([]byte, error) {
	wixl, err := exec.LookPath("wixl")
	if err != nil || rel.Manifest.Wxs == "" {
		return nil, errNoMSI
	}
	dir, err := os.MkdirTemp("", "hoppa-msi-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT name FROM agent_release_files WHERE release_id=?`, rel.ID)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	for _, n := range names {
		b, err := s.db.releaseFile(ctx, rel.ID, n)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			return nil, err
		}
	}
	m := rel.Manifest
	out := filepath.Join(dir, "out.msi")
	args := []string{"-a", "x64", "--includedir", dir, "-D", "Version=" + m.Version,
		"-D", "AgentExe=" + filepath.Join(dir, m.AgentExe), "-D", "HoppaConfig=" + base64.StdEncoding.EncodeToString(config)}
	if m.AppExe != "" {
		args = append(args, "-D", "AppExe="+filepath.Join(dir, m.AppExe))
	}
	args = append(args, "-o", out, filepath.Join(dir, m.Wxs))
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if msg, err := exec.CommandContext(cctx, wixl, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("wixl: %v: %s", err, bytes.TrimSpace(msg))
	}
	return os.ReadFile(out)
}
