package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// System settings (Administration > General and > AI assistant) are stored
// like the sign-in settings: one JSON document in the settings table, API
// keys encrypted with the INTERNAL_KEY-derived key and masked in the API.

type SystemSettings struct {
	PINReveal           bool       `json:"pin_reveal"`            // technicians may look up a device's current PIN
	DeviceRetentionDays int        `json:"device_retention_days"` // devices not seen this long are removed; 0 = never
	NoticeFrom          string     `json:"notice_from"`           // sender shown under service notice popups
	AI                  AISettings `json:"ai"`
	// Administration > Agent security.
	AgentCerts       AgentCertSettings `json:"agent_certs"`
	EnrollKeyAllowed bool              `json:"enroll_key_allowed"` // agents may still register with the shared key
	// The shared enrollment key, set in Administration > Clients (encrypted).
	// Empty: ENROLL_KEY from the environment, if any.
	EnrollKey    string `json:"enroll_key,omitempty"`
	EnrollKeySet bool   `json:"enroll_key_set"`
}

// AISettings configure the AI assistant. It runs in the Next.js console,
// which reads them (with keys) from /internal/ai.
type AISettings struct {
	Enabled         bool         `json:"enabled"`
	Screenshots     bool         `json:"screenshots"` // technicians may attach the remote screen
	RetentionDays   int          `json:"retention_days"`
	RequestsPerHour int          `json:"requests_per_hour"` // per technician
	MaxOutputTokens int          `json:"max_output_tokens"`
	DefaultModel    string       `json:"default_model"` // "<provider id>:<model>"
	Providers       []AIProvider `json:"providers"`
	Models          []AIModel    `json:"models"`
}

// AIModel is one model technicians can pick; Provider is an AIProvider's ID.
// For Azure, Model is the deployment name.
type AIModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Label    string `json:"label"`
}

func (m AIModel) id() string { return m.Provider + ":" + m.Model }

// AIProvider is one configured AI service. Type is anthropic, openai, azure,
// ollama or compatible (any other OpenAI-compatible server).
type AIProvider struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	APIKey     string `json:"api_key,omitempty"`
	APIKeySet  bool   `json:"api_key_set"`
	ClearKey   bool   `json:"clear_key,omitempty"` // input only: remove the stored key
	BaseURL    string `json:"base_url"`
	Resource   string `json:"resource"`    // azure: <resource>.openai.azure.com
	APIVersion string `json:"api_version"` // azure, optional
}

// ollamaDefaultURL reaches Ollama on the Docker host (compose maps host.docker.internal).
const ollamaDefaultURL = "http://host.docker.internal:11434/v1"

var aiProviderNames = map[string]string{
	"anthropic": "Claude", "openai": "OpenAI", "azure": "Azure OpenAI", "ollama": "Ollama", "compatible": "OpenAI-compatible",
}

func defaultSystemSettings() SystemSettings {
	return SystemSettings{
		DeviceRetentionDays: 90,
		NoticeFrom:          "IT",
		AgentCerts:          AgentCertSettings{Mode: certsOff, LifetimeDays: 90},
		EnrollKeyAllowed:    true,
		AI: AISettings{
			RetentionDays: 30, RequestsPerHour: 60, MaxOutputTokens: 2000,
			Providers: []AIProvider{}, Models: []AIModel{},
		},
	}
}

const systemSettingsKey = "system"

func (db *DB) loadSystemSettings(ctx context.Context, key []byte) (SystemSettings, error) {
	s := defaultSystemSettings()
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, systemSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return defaultSystemSettings(), fmt.Errorf("stored system settings: %w", err)
	}
	for i := range s.AI.Providers {
		if s.AI.Providers[i].APIKey, err = decryptSecret(key, s.AI.Providers[i].APIKey); err != nil {
			return s, err
		}
	}
	if s.EnrollKey, err = decryptSecret(key, s.EnrollKey); err != nil {
		return s, err
	}
	return s, nil
}

func (db *DB) saveSystemSettings(ctx context.Context, key []byte, s SystemSettings) error {
	providers := make([]AIProvider, len(s.AI.Providers))
	for i, p := range s.AI.Providers {
		var err error
		if p.APIKey, err = encryptSecret(key, p.APIKey); err != nil {
			return err
		}
		p.APIKeySet, p.ClearKey = false, false
		providers[i] = p
	}
	s.AI.Providers = providers
	var err error
	if s.EnrollKey, err = encryptSecret(key, s.EnrollKey); err != nil {
		return err
	}
	s.EnrollKeySet = false
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO settings (name, value, updated_at) VALUES (?,?,UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE value=VALUES(value), updated_at=VALUES(updated_at)`, systemSettingsKey, string(raw))
	return err
}

// systemStore caches the system settings for a few seconds, so a change made
// on another server (cluster) applies here too.
type systemStore struct {
	db     *DB
	key    []byte
	mu     sync.Mutex
	value  SystemSettings
	loaded time.Time
}

func newSystemStore(db *DB, internalKey string) *systemStore {
	return &systemStore{db: db, key: settingsKeyFrom(internalKey)}
}

func (st *systemStore) get(ctx context.Context) SystemSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.db == nil || time.Since(st.loaded) < settingsTTL {
		return st.value
	}
	s, err := st.db.loadSystemSettings(ctx, st.key)
	if err != nil {
		log.Printf("system settings: %v", err)
	}
	st.value, st.loaded = s, time.Now()
	return s
}

func (st *systemStore) invalidate() {
	st.mu.Lock()
	st.loaded = time.Time{}
	st.mu.Unlock()
}

func maskedSystem(s SystemSettings) SystemSettings {
	providers := make([]AIProvider, len(s.AI.Providers))
	for i, p := range s.AI.Providers {
		p.APIKeySet, p.APIKey = p.APIKey != "", ""
		providers[i] = p
	}
	s.AI.Providers = providers
	s.AI.Models = append([]AIModel{}, s.AI.Models...)
	s.EnrollKeySet, s.EnrollKey = s.EnrollKey != "", ""
	return s
}

// enrollKey is the shared key agents may register with: the one set in
// Administration, else ENROLL_KEY from the environment ("" if neither).
func (s *Server) enrollKey(sys SystemSettings) string {
	if sys.EnrollKey != "" {
		return sys.EnrollKey
	}
	return s.cfg.EnrollKey
}

// handleRevealEnrollKey shows the shared enrollment key, for msiexec
// command lines and scripts. Every look is logged.
func (s *Server) handleRevealEnrollKey(w http.ResponseWriter, r *http.Request) {
	sys := s.sys.get(r.Context())
	log.Printf("shared enrollment key shown to %s", UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, map[string]string{"key": s.enrollKey(sys), "source": s.enrollKeySource(sys)})
}

// enrollKeySource says where the shared key comes from: "settings", "env" or "none".
func (s *Server) enrollKeySource(sys SystemSettings) string {
	switch {
	case sys.EnrollKey != "":
		return "settings"
	case s.cfg.EnrollKey != "":
		return "env"
	}
	return "none"
}

func (s *Server) handleGetSystemSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, maskedSystem(s.sys.get(r.Context())))
}

var (
	aiProviderIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	aiModelRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$`)
	azureNameRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)
)

// handleSaveSystemSettings replaces the settings. Providers are matched by
// ID: an empty API key keeps the stored one, clear_key removes it.
func (s *Server) handleSaveSystemSettings(w http.ResponseWriter, r *http.Request) {
	var n SystemSettings
	if err := readJSON(r, &n); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	bad := func(key string, args ...any) {
		writeError(w, http.StatusBadRequest, tr(r, key, args...))
	}
	if n.DeviceRetentionDays < 0 || n.DeviceRetentionDays > 3650 {
		bad("system.badDeviceRetention")
		return
	}
	if n.NoticeFrom = strings.TrimSpace(n.NoticeFrom); n.NoticeFrom == "" || utf8.RuneCountInString(n.NoticeFrom) > 60 {
		bad("system.badNoticeFrom")
		return
	}
	switch n.AgentCerts.Mode {
	case certsOff, certsOn, certsRequired:
	default:
		n.AgentCerts.Mode = certsOff
	}
	if n.AgentCerts.LifetimeDays != 30 && n.AgentCerts.LifetimeDays != 365 {
		n.AgentCerts.LifetimeDays = 90
	}
	if n.AgentCerts.Mode != certsOff {
		if _, _, err := s.pki.ca(r.Context(), true); err != nil {
			s.internalError(w, "create agent CA", err)
			return
		}
	}
	a := &n.AI
	if a.RetentionDays < 1 || a.RetentionDays > 3650 || a.RequestsPerHour < 1 || a.RequestsPerHour > 10000 ||
		a.MaxOutputTokens < 100 || a.MaxOutputTokens > 64000 {
		bad("system.badAILimits")
		return
	}

	cur := s.sys.get(r.Context())
	// An empty enrollment key keeps the stored one; a new one must be long enough to guess.
	if n.EnrollKey = strings.TrimSpace(n.EnrollKey); n.EnrollKey == "" {
		n.EnrollKey = cur.EnrollKey
	} else if len(n.EnrollKey) < 16 || len(n.EnrollKey) > 200 {
		bad("system.enrollKeyShort")
		return
	}
	curKeys := map[string]string{}
	for _, p := range cur.AI.Providers {
		curKeys[p.ID] = p.APIKey
	}
	ids := map[string]*AIProvider{}
	for i := range a.Providers {
		p := &a.Providers[i]
		if _, ok := aiProviderNames[p.Type]; !ok {
			bad("system.badProvider", "name", p.Name)
			return
		}
		if p.Name = strings.TrimSpace(p.Name); p.Name == "" {
			p.Name = aiProviderNames[p.Type]
		}
		if p.ID = strings.ToLower(strings.TrimSpace(p.ID)); p.ID == "" {
			p.ID = uniqueProviderID(p.Type, ids)
		}
		if !aiProviderIDRe.MatchString(p.ID) || ids[p.ID] != nil {
			bad("system.badProvider", "name", p.Name)
			return
		}
		ids[p.ID] = p
		switch {
		case p.ClearKey:
			p.APIKey = ""
		case p.APIKey == "":
			p.APIKey = curKeys[p.ID]
		}
		p.APIKey, p.ClearKey = strings.TrimSpace(p.APIKey), false
		p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		p.Resource, p.APIVersion = strings.ToLower(strings.TrimSpace(p.Resource)), strings.TrimSpace(p.APIVersion)
		if p.Type == "ollama" && p.BaseURL == "" {
			p.BaseURL = ollamaDefaultURL
		}
		if p.Type != "azure" {
			p.Resource, p.APIVersion = "", ""
		}
		switch {
		case p.BaseURL != "" && !validURL(p.BaseURL):
			bad("system.badBaseURL", "url", p.BaseURL)
			return
		case p.Type == "compatible" && p.BaseURL == "":
			bad("system.baseURLRequired", "name", p.Name)
			return
		case p.Type == "azure" && p.BaseURL == "" && !azureNameRe.MatchString(p.Resource):
			bad("system.azureResource", "name", p.Name)
			return
		}
	}

	seen := map[string]bool{}
	for i := range a.Models {
		m := &a.Models[i]
		m.Model, m.Label = strings.TrimSpace(m.Model), strings.TrimSpace(m.Label)
		if ids[m.Provider] == nil || !aiModelRe.MatchString(m.Model) || seen[m.id()] {
			bad("system.badModel", "model", m.Model)
			return
		}
		seen[m.id()] = true
		if m.Label == "" {
			m.Label = m.Model
		}
	}
	if !seen[a.DefaultModel] {
		a.DefaultModel = ""
		if len(a.Models) > 0 {
			a.DefaultModel = a.Models[0].id()
		}
	}
	if a.Enabled {
		if len(a.Models) == 0 {
			bad("system.noModel")
			return
		}
		for _, m := range a.Models {
			if p := ids[m.Provider]; p.APIKey == "" && (p.Type == "anthropic" || p.Type == "openai" || p.Type == "azure") {
				bad("system.keyMissing", "provider", p.Name)
				return
			}
		}
	}
	if !a.Enabled {
		a.Screenshots = false
	}
	if err := s.db.saveSystemSettings(r.Context(), s.sys.key, n); err != nil {
		s.internalError(w, "save system settings", err)
		return
	}
	s.sys.invalidate()
	log.Printf("system settings changed by %s", UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, maskedSystem(s.sys.get(r.Context())))
}

func uniqueProviderID(base string, taken map[string]*AIProvider) string {
	id := base
	for i := 2; taken[id] != nil; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}

// handleInternalAI gives the Next.js console the AI settings with keys. INTERNAL_KEY only.
func (s *Server) handleInternalAI(w http.ResponseWriter, r *http.Request) {
	if !constantTimeEqual(r.Header.Get("X-Internal-Key"), s.cfg.InternalKey) {
		writeError(w, http.StatusUnauthorized, "invalid internal key")
		return
	}
	writeJSON(w, http.StatusOK, s.sys.get(r.Context()).AI)
}
