package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/big"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"hoppa-admin/libs/proto"
)

// DB wraps the MariaDB connection pool with typed queries.
type DB struct{ *sql.DB }

var schema = []string{
	`CREATE TABLE IF NOT EXISTS device_groups (
		id INT AUTO_INCREMENT PRIMARY KEY,
		name VARCHAR(128) NOT NULL,
		created_at DATETIME NOT NULL,
		UNIQUE KEY uq_group_name (name)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS devices (
		id CHAR(9) PRIMARY KEY,
		token_hash CHAR(64) NOT NULL,
		hostname VARCHAR(255) NOT NULL DEFAULT '',
		alias VARCHAR(255) NOT NULL DEFAULT '',
		os VARCHAR(255) NOT NULL DEFAULT '',
		os_user VARCHAR(255) NOT NULL DEFAULT '',
		agent_version VARCHAR(64) NOT NULL DEFAULT '',
		local_ip VARCHAR(64) NOT NULL DEFAULT '',
		remote_ip VARCHAR(64) NOT NULL DEFAULT '',
		notes VARCHAR(2000) NOT NULL DEFAULT '',
		group_id INT NULL,
		created_at DATETIME NOT NULL,
		last_seen DATETIME NULL,
		KEY idx_devices_hostname (hostname),
		CONSTRAINT fk_devices_group FOREIGN KEY (group_id) REFERENCES device_groups(id) ON DELETE SET NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS users (
		id INT AUTO_INCREMENT PRIMARY KEY,
		subject VARCHAR(255) NOT NULL,
		email VARCHAR(255) NOT NULL DEFAULT '',
		display_name VARCHAR(255) NOT NULL DEFAULT '',
		role VARCHAR(32) NOT NULL DEFAULT 'technician',
		created_at DATETIME NOT NULL,
		last_login DATETIME NOT NULL,
		UNIQUE KEY uq_users_subject (subject)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS web_sessions (
		token_hash CHAR(64) PRIMARY KEY,
		user_id INT NOT NULL,
		created_at DATETIME NOT NULL,
		expires_at DATETIME NOT NULL,
		KEY idx_ws_expires (expires_at),
		CONSTRAINT fk_ws_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS session_log (
		id CHAR(32) PRIMARY KEY,
		device_id CHAR(9) NOT NULL,
		user_id INT NULL,
		user_name VARCHAR(255) NOT NULL DEFAULT '',
		client_ip VARCHAR(64) NOT NULL DEFAULT '',
		status VARCHAR(32) NOT NULL,
		started_at DATETIME NOT NULL,
		connected_at DATETIME NULL,
		ended_at DATETIME NULL,
		bytes_up BIGINT NOT NULL DEFAULT 0,
		bytes_down BIGINT NOT NULL DEFAULT 0,
		KEY idx_sl_device (device_id),
		KEY idx_sl_started (started_at)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS roles (
		id INT AUTO_INCREMENT PRIMARY KEY,
		rkey VARCHAR(64) NOT NULL,
		name VARCHAR(128) NOT NULL,
		idp_groups VARCHAR(1000) NOT NULL DEFAULT '',
		is_admin TINYINT(1) NOT NULL DEFAULT 0,
		all_devices TINYINT(1) NOT NULL DEFAULT 0,
		can_connect TINYINT(1) NOT NULL DEFAULT 1,
		can_reveal_pin TINYINT(1) NOT NULL DEFAULT 0,
		can_edit_devices TINYINT(1) NOT NULL DEFAULT 0,
		can_view_all_sessions TINYINT(1) NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		UNIQUE KEY uq_roles_key (rkey)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS role_device_groups (
		role_id INT NOT NULL,
		group_id INT NOT NULL,
		PRIMARY KEY (role_id, group_id),
		CONSTRAINT fk_rdg_role FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE,
		CONSTRAINT fk_rdg_group FOREIGN KEY (group_id) REFERENCES device_groups(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	// Role-based access replaces the old users.role column, which is kept but unused.
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS role_id INT NULL,
		ADD COLUMN IF NOT EXISTS role_manual TINYINT(1) NOT NULL DEFAULT 0,
		ADD COLUMN IF NOT EXISTS auth_method VARCHAR(16) NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS last_seen DATETIME NULL,
		ADD COLUMN IF NOT EXISTS disabled TINYINT(1) NOT NULL DEFAULT 0,
		MODIFY last_login DATETIME NULL`,
	`CREATE TABLE IF NOT EXISTS notices (
		id INT AUTO_INCREMENT PRIMARY KEY,
		body VARCHAR(1000) NOT NULL,
		all_clients TINYINT(1) NOT NULL DEFAULT 1,
		from_label VARCHAR(255) NOT NULL DEFAULT '',
		created_by INT NULL,
		created_by_name VARCHAR(255) NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL,
		expires_at DATETIME NOT NULL,
		revoked_at DATETIME NULL,
		KEY idx_notices_expires (expires_at)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS notice_groups (
		notice_id INT NOT NULL,
		group_id INT NOT NULL,
		PRIMARY KEY (notice_id, group_id),
		CONSTRAINT fk_ng_notice FOREIGN KEY (notice_id) REFERENCES notices(id) ON DELETE CASCADE,
		CONSTRAINT fk_ng_group FOREIGN KEY (group_id) REFERENCES device_groups(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS notice_deliveries (
		notice_id INT NOT NULL,
		device_id CHAR(9) NOT NULL,
		delivered_at DATETIME NOT NULL,
		PRIMARY KEY (notice_id, device_id),
		CONSTRAINT fk_nd_notice FOREIGN KEY (notice_id) REFERENCES notices(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS user_device_groups (
		user_id INT NOT NULL,
		group_id INT NOT NULL,
		PRIMARY KEY (user_id, group_id),
		CONSTRAINT fk_udg_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
		CONSTRAINT fk_udg_group FOREIGN KEY (group_id) REFERENCES device_groups(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`ALTER TABLE roles ADD COLUMN IF NOT EXISTS can_use_ai TINYINT(1) NOT NULL DEFAULT 0`,
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS password_hash VARCHAR(100) NULL,
		ADD COLUMN IF NOT EXISTS setup_account TINYINT(1) NOT NULL DEFAULT 0`,
	`CREATE TABLE IF NOT EXISTS settings (
		name VARCHAR(64) PRIMARY KEY,
		value MEDIUMTEXT NOT NULL,
		updated_at DATETIME NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`ALTER TABLE roles ADD COLUMN IF NOT EXISTS can_ai_screenshot TINYINT(1) NOT NULL DEFAULT 0`,
	`CREATE TABLE IF NOT EXISTS ai_conversations (
		id CHAR(32) PRIMARY KEY,
		user_id INT NOT NULL,
		session_id CHAR(32) NULL,
		device_id CHAR(9) NULL,
		title VARCHAR(200) NOT NULL DEFAULT '',
		model VARCHAR(100) NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL,
		KEY idx_aic_user (user_id, updated_at),
		CONSTRAINT fk_aic_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS ai_messages (
		id BIGINT AUTO_INCREMENT PRIMARY KEY,
		conversation_id CHAR(32) NOT NULL,
		role VARCHAR(16) NOT NULL,
		content MEDIUMTEXT NOT NULL,
		input_tokens INT NOT NULL DEFAULT 0,
		output_tokens INT NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		KEY idx_aim_conv (conversation_id, id),
		KEY idx_aim_time (created_at),
		CONSTRAINT fk_aim_conv FOREIGN KEY (conversation_id) REFERENCES ai_conversations(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS user_prefs (
		user_id INT PRIMARY KEY,
		prefs TEXT NOT NULL,
		CONSTRAINT fk_up_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS user_favorites (
		user_id INT NOT NULL,
		device_id CHAR(9) NOT NULL,
		created_at DATETIME NOT NULL,
		PRIMARY KEY (user_id, device_id),
		CONSTRAINT fk_uf_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
		CONSTRAINT fk_uf_device FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	// Accounts with several sign-in methods and roles (accounts.go).
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS username VARCHAR(128) NULL,
		ADD COLUMN IF NOT EXISTS login_methods VARCHAR(64) NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS ldap_guid VARCHAR(64) NULL,
		ADD COLUMN IF NOT EXISTS ldap_dn VARCHAR(512) NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS ldap_synced TINYINT(1) NOT NULL DEFAULT 0,
		ADD COLUMN IF NOT EXISTS disabled_by_sync TINYINT(1) NOT NULL DEFAULT 0`,
	`ALTER TABLE users ADD UNIQUE INDEX IF NOT EXISTS uq_users_username (username)`,
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS ldap_missing_since DATETIME NULL`,
	// Agent certificates (agentpki.go).
	`CREATE TABLE IF NOT EXISTS device_certs (
		serial VARCHAR(40) PRIMARY KEY,
		device_id CHAR(9) NOT NULL,
		fingerprint CHAR(64) NOT NULL,
		not_before DATETIME NOT NULL,
		not_after DATETIME NOT NULL,
		revoked_at DATETIME NULL,
		created_at DATETIME NOT NULL,
		KEY idx_device_certs_device (device_id),
		CONSTRAINT fk_dc_device FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	// Client installers (installers.go).
	`CREATE TABLE IF NOT EXISTS installer_profiles (
		id INT AUTO_INCREMENT PRIMARY KEY,
		name VARCHAR(128) NOT NULL,
		os VARCHAR(16) NOT NULL,
		server_url VARCHAR(255) NOT NULL,
		group_id INT NULL,
		token_enc VARCHAR(255) NOT NULL,
		token_hash CHAR(64) NOT NULL,
		token_expires_at DATETIME NULL,
		revoked TINYINT(1) NOT NULL DEFAULT 0,
		uses INT NOT NULL DEFAULT 0,
		last_used_at DATETIME NULL,
		options TEXT NOT NULL,
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL,
		UNIQUE KEY uq_installer_token (token_hash),
		CONSTRAINT fk_ip_group FOREIGN KEY (group_id) REFERENCES device_groups(id) ON DELETE SET NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_releases (
		id INT AUTO_INCREMENT PRIMARY KEY,
		version VARCHAR(32) NOT NULL,
		manifest TEXT NOT NULL,
		uploaded_at DATETIME NOT NULL,
		uploaded_by VARCHAR(255) NOT NULL DEFAULT ''
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_release_files (
		release_id INT NOT NULL,
		name VARCHAR(100) NOT NULL,
		chunk INT NOT NULL,
		data MEDIUMBLOB NOT NULL,
		PRIMARY KEY (release_id, name, chunk),
		CONSTRAINT fk_arf_release FOREIGN KEY (release_id) REFERENCES agent_releases(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`ALTER TABLE users ADD UNIQUE INDEX IF NOT EXISTS uq_users_ldap_guid (ldap_guid)`,
	`CREATE TABLE IF NOT EXISTS user_roles (
		user_id INT NOT NULL,
		role_id INT NOT NULL,
		source VARCHAR(8) NOT NULL,
		PRIMARY KEY (user_id, role_id, source),
		CONSTRAINT fk_ur_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
		CONSTRAINT fk_ur_role FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
}

// OpenDB connects to MariaDB (waiting for it to come up) and applies the schema.
func OpenDB(ctx context.Context, dsn string) (*DB, error) {
	sqldb, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(25)
	sqldb.SetMaxIdleConns(5)
	sqldb.SetConnMaxLifetime(5 * time.Minute)

	deadline := time.Now().Add(2 * time.Minute)
	for {
		err = sqldb.PingContext(ctx)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("database not reachable: %w", err)
		}
		log.Printf("waiting for database: %v", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	for _, stmt := range schema {
		if _, err := sqldb.ExecContext(ctx, stmt); err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return &DB{sqldb}, nil
}

// ---- Devices ---------------------------------------------------------------

// Device is an address book entry.
type Device struct {
	ID        string     `json:"id"`
	Hostname  string     `json:"hostname"`
	Alias     string     `json:"alias"`
	OS        string     `json:"os"`
	User      string     `json:"user"`
	Version   string     `json:"version"`
	LocalIP   string     `json:"local_ip"`
	RemoteIP  string     `json:"remote_ip"`
	Notes     string     `json:"notes"`
	GroupID   *int64     `json:"group_id"`
	GroupName string     `json:"group_name"`
	CreatedAt time.Time  `json:"created_at"`
	LastSeen  *time.Time `json:"last_seen"`
	Online    bool       `json:"online"`
	Favorite  bool       `json:"favorite"` // for the requesting technician
	// CertExpires is when the device's newest valid certificate expires (nil: none).
	CertExpires *time.Time `json:"cert_expires"`
}

func randomDeviceID() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%09d", n.Int64()+100000000), nil
}

// CreateDevice registers a new device and returns its ID.
func (db *DB) CreateDevice(ctx context.Context, info proto.DeviceInfo, tokenHash, remoteIP string) (string, error) {
	for range 20 {
		id, err := randomDeviceID()
		if err != nil {
			return "", err
		}
		_, err = db.ExecContext(ctx, `INSERT INTO devices
			(id, token_hash, hostname, os, os_user, agent_version, local_ip, remote_ip, created_at)
			VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`,
			id, tokenHash, trunc(info.Hostname, 255), trunc(info.OS, 255), trunc(info.User, 255),
			trunc(info.Version, 64), trunc(info.LocalIP, 64), trunc(remoteIP, 64))
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 { // duplicate key, try another ID
			continue
		}
		return id, err
	}
	return "", errors.New("could not allocate a unique device ID")
}

// AuthenticateDevice checks a device token.
func (db *DB) AuthenticateDevice(ctx context.Context, id, tokenHash string) (bool, error) {
	var stored string
	err := db.QueryRowContext(ctx, `SELECT token_hash FROM devices WHERE id=?`, id).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return constantTimeEqual(stored, tokenHash), nil
}

// UpdateDeviceInfo stores what the agent reported about itself.
func (db *DB) UpdateDeviceInfo(ctx context.Context, id string, info proto.DeviceInfo, remoteIP string) error {
	_, err := db.ExecContext(ctx, `UPDATE devices SET hostname=?, os=?, os_user=?, agent_version=?,
		local_ip=?, remote_ip=?, last_seen=UTC_TIMESTAMP() WHERE id=?`,
		trunc(info.Hostname, 255), trunc(info.OS, 255), trunc(info.User, 255), trunc(info.Version, 64),
		trunc(info.LocalIP, 64), trunc(remoteIP, 64), id)
	return err
}

// TouchDevice updates last_seen.
func (db *DB) TouchDevice(ctx context.Context, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE devices SET last_seen=UTC_TIMESTAMP() WHERE id=?`, id)
	return err
}

const deviceSelect = `SELECT d.id, d.hostname, d.alias, d.os, d.os_user, d.agent_version, d.local_ip,
	d.remote_ip, d.notes, d.group_id, COALESCE(g.name, ''), d.created_at, d.last_seen,
	(SELECT MAX(c.not_after) FROM device_certs c WHERE c.device_id = d.id AND c.revoked_at IS NULL AND c.not_after > UTC_TIMESTAMP())
	FROM devices d LEFT JOIN device_groups g ON g.id = d.group_id`

func scanDevice(row interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	var gid sql.NullInt64
	var seen, certExpires sql.NullTime
	if err := row.Scan(&d.ID, &d.Hostname, &d.Alias, &d.OS, &d.User, &d.Version, &d.LocalIP,
		&d.RemoteIP, &d.Notes, &gid, &d.GroupName, &d.CreatedAt, &seen, &certExpires); err != nil {
		return nil, err
	}
	if certExpires.Valid {
		d.CertExpires = &certExpires.Time
	}
	if gid.Valid {
		d.GroupID = &gid.Int64
	}
	if seen.Valid {
		d.LastSeen = &seen.Time
	}
	return &d, nil
}

// ListDevices returns the whole address book.
func (db *DB) ListDevices(ctx context.Context) ([]*Device, error) {
	rows, err := db.QueryContext(ctx, deviceSelect+` ORDER BY COALESCE(NULLIF(d.alias,''), d.hostname)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDevice returns a single device or sql.ErrNoRows.
func (db *DB) GetDevice(ctx context.Context, id string) (*Device, error) {
	return scanDevice(db.QueryRowContext(ctx, deviceSelect+` WHERE d.id=?`, id))
}

// SetDeviceGroup moves a device to a client group (nil = no group).
func (db *DB) SetDeviceGroup(ctx context.Context, id string, groupID *int64) error {
	_, err := db.ExecContext(ctx, `UPDATE devices SET group_id=? WHERE id=?`, groupID, id)
	return err
}

// UpdateDevice edits the display name and notes of a device.
func (db *DB) UpdateDevice(ctx context.Context, id, alias, notes string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE devices SET alias=?, notes=? WHERE id=?`,
		trunc(alias, 255), trunc(notes, 2000), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT 1 FROM devices WHERE id=?`, id).Scan(&exists); err != nil {
			return false, nil
		}
	}
	return true, nil
}

// DeleteDevice removes a device from the address book.
func (db *DB) DeleteDevice(ctx context.Context, id string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM devices WHERE id=?`, id)
	return err
}

// ---- Groups ----------------------------------------------------------------

// Group is an address book folder.
type Group struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Devices int    `json:"devices"`
}

func (db *DB) ListGroups(ctx context.Context) ([]Group, error) {
	rows, err := db.QueryContext(ctx, `SELECT g.id, g.name, COUNT(d.id) FROM device_groups g
		LEFT JOIN devices d ON d.group_id = g.id GROUP BY g.id, g.name ORDER BY g.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name, &g.Devices); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (db *DB) CreateGroup(ctx context.Context, name string) (int64, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO device_groups (name, created_at) VALUES (?, UTC_TIMESTAMP())`, trunc(name, 128))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (db *DB) RenameGroup(ctx context.Context, id int64, name string) error {
	_, err := db.ExecContext(ctx, `UPDATE device_groups SET name=? WHERE id=?`, trunc(name, 128), id)
	return err
}

func (db *DB) DeleteGroup(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM device_groups WHERE id=?`, id)
	return err
}

// ---- Remote session audit log ---------------------------------------------

// SessionLogEntry is one row of the remote session audit log.
type SessionLogEntry struct {
	ID          string     `json:"id"`
	DeviceID    string     `json:"device_id"`
	DeviceName  string     `json:"device_name"`
	UserName    string     `json:"user_name"`
	ClientIP    string     `json:"client_ip"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"started_at"`
	ConnectedAt *time.Time `json:"connected_at"`
	EndedAt     *time.Time `json:"ended_at"`
	BytesUp     int64      `json:"bytes_up"`
	BytesDown   int64      `json:"bytes_down"`
}

func (db *DB) LogSessionStart(ctx context.Context, id, deviceID string, u *User, clientIP string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO session_log (id, device_id, user_id, user_name, client_ip, status, started_at)
		VALUES (?,?,?,?,?,'requested',UTC_TIMESTAMP())`, id, deviceID, u.ID, trunc(u.Label(), 255), trunc(clientIP, 64))
	return err
}

// CloseInterruptedSessions marks sessions that were still open when the
// server stopped; relays live in memory, so none of them survived.
func (db *DB) CloseInterruptedSessions(ctx context.Context) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE session_log SET status='interrupted', ended_at=UTC_TIMESTAMP()
		WHERE ended_at IS NULL AND status IN ('requested','active')`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// LogPINReveal records that a technician looked up a device's PIN.
func (db *DB) LogPINReveal(ctx context.Context, deviceID string, u *User, clientIP string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO session_log (id, device_id, user_id, user_name, client_ip, status, started_at, ended_at)
		VALUES (?,?,?,?,?,'pin_revealed',UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
		randHex(16), deviceID, u.ID, trunc(u.Label(), 255), trunc(clientIP, 64))
	return err
}

func (db *DB) LogSessionConnected(ctx context.Context, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE session_log SET status='active', connected_at=UTC_TIMESTAMP() WHERE id=?`, id)
	return err
}

func (db *DB) LogSessionEnd(ctx context.Context, id, status string, up, down int64) error {
	_, err := db.ExecContext(ctx, `UPDATE session_log SET status=?, ended_at=UTC_TIMESTAMP(), bytes_up=?, bytes_down=? WHERE id=?`,
		status, up, down, id)
	return err
}

// SessionLogFilter selects audit entries; zero values match everything.
type SessionLogFilter struct {
	UserID   int64
	DeviceID string
	Statuses []string
	Limit    int
	Offset   int
}

// ListSessionLog returns one page of the newest audit entries and the
// number of entries matching the filter.
func (db *DB) ListSessionLog(ctx context.Context, f SessionLogFilter) ([]SessionLogEntry, int, error) {
	where := ` WHERE 1=1`
	var args []any
	if f.UserID != 0 {
		where += ` AND l.user_id=?`
		args = append(args, f.UserID)
	}
	if f.DeviceID != "" {
		where += ` AND l.device_id=?`
		args = append(args, f.DeviceID)
	}
	if len(f.Statuses) > 0 {
		where += ` AND l.status IN (?` + strings.Repeat(`,?`, len(f.Statuses)-1) + `)`
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_log l`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT l.id, l.device_id, COALESCE(NULLIF(d.alias,''), d.hostname, ''), l.user_name, l.client_ip,
		l.status, l.started_at, l.connected_at, l.ended_at, l.bytes_up, l.bytes_down
		FROM session_log l LEFT JOIN devices d ON d.id = l.device_id` + where + ` ORDER BY l.started_at DESC LIMIT ? OFFSET ?`
	args = append(args, f.Limit, f.Offset)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []SessionLogEntry{}
	for rows.Next() {
		var e SessionLogEntry
		var conn, end sql.NullTime
		if err := rows.Scan(&e.ID, &e.DeviceID, &e.DeviceName, &e.UserName, &e.ClientIP, &e.Status,
			&e.StartedAt, &conn, &end, &e.BytesUp, &e.BytesDown); err != nil {
			return nil, 0, err
		}
		if conn.Valid {
			e.ConnectedAt = &conn.Time
		}
		if end.Valid {
			e.EndedAt = &end.Time
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
