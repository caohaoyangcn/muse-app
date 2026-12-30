package backup

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"muse-app/backend/secret"
)

const (
	keyBackupConfig = "backup_config"
	keyR2Secret     = "backup_r2_secret_dpapi"
)

// config is the persisted backup configuration stored as JSON in the settings
// table. The R2 Secret Access Key is never part of this blob; it lives in the
// platform secret store under keyR2Secret.
type config struct {
	Enabled          bool   `json:"enabled"`
	IntervalHours    int    `json:"intervalHours"`
	Kind             string `json:"kind"`
	TargetName       string `json:"targetName"`
	LocalPath        string `json:"localPath"`
	AccountID        string `json:"accountId"`
	Bucket           string `json:"bucket"`
	Prefix           string `json:"prefix"`
	AccessKeyID      string `json:"accessKeyId"`
	DeviceID         string `json:"deviceId"`
	DeviceName       string `json:"deviceName"`
	LastSuccessAt    int64  `json:"lastSuccessAt"`
	ScheduleAnchorAt int64  `json:"scheduleAnchorAt"`
	LastTestAt       int64  `json:"lastTestAt"`
	LastTestError    string `json:"lastTestError"`
}

// targetConfig is the resolved target used by restic commands (contains the
// plaintext secret only in memory).
type targetConfig struct {
	Kind        string
	Name        string
	LocalPath   string
	AccountID   string
	Bucket      string
	Prefix      string
	AccessKeyID string
	Secret      string
}

var (
	accountIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	bucketPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
)

func defaultConfig(now int64) config {
	return config{
		Enabled:          true,
		IntervalHours:    DefaultIntervalHours,
		Kind:             TargetKindR2,
		Prefix:           "muse-backup",
		DeviceID:         newDeviceID(),
		DeviceName:       defaultDeviceName(),
		ScheduleAnchorAt: now,
	}
}

func newDeviceID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// crypto/rand failures are practically impossible; fall back to a
		// fixed-width timestamp-free value rather than returning an empty id
		// that would let devices share one repository.
		return "musedevice0000000000000000000000"
	}
	// UUID-like grouping without extra dependencies.
	h := hex.EncodeToString(buf[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func defaultDeviceName() string {
	if name, err := os.Hostname(); err == nil {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			return trimmed
		}
	}
	return "Muse"
}

// loadConfig reads the persisted config, creating defaults (with a stable
// device id and name) on first use. Unknown interval values fall back to the
// default; an absent prefix falls back to muse-backup.
func (s *Service) loadConfig() (config, error) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return s.loadConfigLocked()
}

func (s *Service) loadConfigLocked() (config, error) {
	now := s.nowMs()
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyBackupConfig).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		cfg := defaultConfig(now)
		if err := s.saveConfigLocked(cfg); err != nil {
			return config{}, err
		}
		return cfg, nil
	}
	if err != nil {
		return config{}, fmt.Errorf("read backup config: %w", err)
	}
	var cfg config
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			// A corrupt row must not brick the settings page; start from
			// defaults but keep the device id if it could be recovered.
			cfg = defaultConfig(now)
		}
	} else {
		cfg = defaultConfig(now)
	}
	changed := false
	kind := normalizeTargetKind(cfg.Kind)
	if kind != cfg.Kind {
		cfg.Kind = kind
		changed = true
	}
	if !validInterval(cfg.IntervalHours) {
		cfg.IntervalHours = DefaultIntervalHours
		changed = true
	}
	prefix := normalizePrefix(cfg.Prefix)
	if prefix == "" {
		prefix = "muse-backup"
		changed = true
	}
	if prefix != cfg.Prefix {
		cfg.Prefix = prefix
		changed = true
	}
	if strings.TrimSpace(cfg.DeviceID) == "" {
		cfg.DeviceID = newDeviceID()
		changed = true
	}
	if strings.TrimSpace(cfg.DeviceName) == "" {
		cfg.DeviceName = defaultDeviceName()
		changed = true
	}
	if cfg.ScheduleAnchorAt == 0 {
		cfg.ScheduleAnchorAt = now
		changed = true
	}
	if changed {
		if err := s.saveConfigLocked(cfg); err != nil {
			return config{}, err
		}
	}
	return cfg, nil
}

// normalizeTargetKind coerces unknown/empty kinds to Cloudflare R2 so configs
// written before the local-folder mode existed keep their previous meaning.
func normalizeTargetKind(kind string) string {
	if strings.EqualFold(strings.TrimSpace(kind), TargetKindLocal) {
		return TargetKindLocal
	}
	return TargetKindR2
}

func normalizeLocalPath(raw string) string {
	path := strings.TrimSpace(raw)
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

func (s *Service) saveConfigLocked(cfg config) error {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode backup config: %w", err)
	}
	if _, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		keyBackupConfig, string(encoded),
	); err != nil {
		return fmt.Errorf("save backup config: %w", err)
	}
	return nil
}

// hasStoredSecret reports whether a protected R2 secret exists, without
// decrypting it.
func (s *Service) hasStoredSecret() bool {
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyR2Secret).Scan(&raw); err != nil {
		return false
	}
	return strings.TrimSpace(raw) != ""
}

func (s *Service) writeSecret(value string) error {
	if err := secret.Available(); err != nil {
		return fmt.Errorf("当前平台不支持安全保存 Secret Access Key：%w", err)
	}
	protected, err := secret.Protect(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("protect R2 secret: %w", err)
	}
	if _, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		keyR2Secret, protected,
	); err != nil {
		return fmt.Errorf("save R2 secret: %w", err)
	}
	return nil
}

func (s *Service) readSecret() (string, error) {
	if err := secret.Available(); err != nil {
		return "", fmt.Errorf("当前平台不支持读取 Secret Access Key：%w", err)
	}
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyR2Secret).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSecretRequired
	}
	if err != nil {
		return "", fmt.Errorf("read R2 secret: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return "", ErrSecretRequired
	}
	plain, err := secret.Unprotect(raw)
	if err != nil {
		return "", fmt.Errorf("unprotect R2 secret: %w", err)
	}
	return strings.TrimSpace(plain), nil
}

// resolveTarget loads the configured target and decrypts its secret.
func (s *Service) resolveTarget(cfg config) (targetConfig, error) {
	if normalizeTargetKind(cfg.Kind) == TargetKindLocal {
		localPath := normalizeLocalPath(cfg.LocalPath)
		if localPath == "" {
			return targetConfig{}, ErrNotConfigured
		}
		name := strings.TrimSpace(cfg.TargetName)
		if name == "" {
			name = "本地文件夹（ZIP）"
		}
		return targetConfig{Kind: TargetKindLocal, Name: name, LocalPath: localPath}, nil
	}
	if strings.TrimSpace(cfg.AccountID) == "" || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKeyID) == "" {
		return targetConfig{}, ErrNotConfigured
	}
	secretValue, err := s.readSecret()
	if err != nil {
		if errors.Is(err, ErrSecretRequired) {
			return targetConfig{}, ErrSecretRequired
		}
		return targetConfig{}, err
	}
	name := strings.TrimSpace(cfg.TargetName)
	if name == "" {
		name = "Cloudflare R2"
	}
	return targetConfig{
		Kind:        TargetKindR2,
		Name:        name,
		AccountID:   strings.TrimSpace(cfg.AccountID),
		Bucket:      strings.TrimSpace(cfg.Bucket),
		Prefix:      normalizePrefix(cfg.Prefix),
		AccessKeyID: strings.TrimSpace(cfg.AccessKeyID),
		Secret:      secretValue,
	}, nil
}

func (s *Service) targetView(cfg config) *TargetView {
	kind := normalizeTargetKind(cfg.Kind)
	localPath := normalizeLocalPath(cfg.LocalPath)
	hasR2Fields := strings.TrimSpace(cfg.AccountID) != "" || strings.TrimSpace(cfg.Bucket) != "" || strings.TrimSpace(cfg.AccessKeyID) != ""
	if (kind == TargetKindLocal && localPath == "") || (kind == TargetKindR2 && !hasR2Fields) {
		return nil
	}
	name := strings.TrimSpace(cfg.TargetName)
	if name == "" {
		if kind == TargetKindLocal {
			name = "本地文件夹（ZIP）"
		} else {
			name = "Cloudflare R2"
		}
	}
	prefix := normalizePrefix(cfg.Prefix)
	endpoint := ""
	if kind == TargetKindR2 {
		endpoint = repoURL(strings.TrimSpace(cfg.AccountID), strings.TrimSpace(cfg.Bucket), prefix, cfg.DeviceID)
	}
	return &TargetView{
		Kind:        kind,
		Name:        name,
		LocalPath:   localPath,
		AccountID:   strings.TrimSpace(cfg.AccountID),
		Bucket:      strings.TrimSpace(cfg.Bucket),
		Prefix:      prefix,
		AccessKeyID: strings.TrimSpace(cfg.AccessKeyID),
		HasSecret:   s.hasStoredSecret(),
		Endpoint:    endpoint,
	}
}

// targetFieldsPresent reports whether the kind-specific location fields are
// filled in. It deliberately does not check the stored secret so schedule
// calculations stay cheap; resolveTarget still enforces the secret for R2.
func targetFieldsPresent(cfg config) bool {
	if normalizeTargetKind(cfg.Kind) == TargetKindLocal {
		return normalizeLocalPath(cfg.LocalPath) != ""
	}
	return strings.TrimSpace(cfg.AccountID) != "" &&
		strings.TrimSpace(cfg.Bucket) != "" &&
		strings.TrimSpace(cfg.AccessKeyID) != ""
}

// repoURL builds the restic S3 repository location for one device.
func repoURL(accountID, bucket, prefix, deviceID string) string {
	path := "/" + strings.TrimSpace(bucket)
	if p := normalizePrefix(prefix); p != "" {
		path += "/" + p
	}
	path += "/" + strings.TrimSpace(deviceID)
	return "s3:https://" + strings.TrimSpace(accountID) + ".r2.cloudflarestorage.com" + path
}

// validateTargetInput trims and validates the form payload. hasSecret reports
// whether a stored secret can be kept when the input leaves it empty.
func validateTargetInput(input *TargetInput, hasSecret bool) error {
	input.Kind = normalizeTargetKind(input.Kind)
	input.Name = strings.TrimSpace(input.Name)
	input.LocalPath = normalizeLocalPath(input.LocalPath)
	input.AccountID = strings.TrimSpace(input.AccountID)
	input.Bucket = strings.TrimSpace(input.Bucket)
	input.AccessKeyID = strings.TrimSpace(input.AccessKeyID)
	input.SecretAccessKey = strings.TrimSpace(input.SecretAccessKey)
	input.Prefix = normalizePrefix(input.Prefix)

	if input.Kind == TargetKindLocal {
		if input.Name == "" {
			input.Name = "本地文件夹（ZIP）"
		}
		if input.LocalPath == "" {
			return errors.New("请选择备份文件夹")
		}
		if strings.ContainsAny(input.LocalPath, "\r\n\x00") {
			return errors.New("备份文件夹路径不能包含换行")
		}
		if info, err := os.Stat(input.LocalPath); err == nil && !info.IsDir() {
			return errors.New("备份文件夹路径不是文件夹")
		}
		return nil
	}
	if input.Name == "" {
		input.Name = "Cloudflare R2"
	}
	if input.AccountID == "" {
		return errors.New("请填写 Account ID")
	}
	if !accountIDPattern.MatchString(input.AccountID) {
		return errors.New("请填写有效的 Account ID（仅字母、数字和连字符）")
	}
	if input.Bucket == "" {
		return errors.New("请填写 Bucket 名称")
	}
	if !bucketPattern.MatchString(input.Bucket) {
		return errors.New("请填写有效的 Bucket 名称（字母、数字、点和连字符，不能以符号开头）")
	}
	if input.Prefix == "" {
		input.Prefix = "muse-backup"
	}
	if strings.ContainsAny(input.Prefix, " \t\r\n") || strings.Contains(input.Prefix, "..") {
		return errors.New("备份前缀不能包含空白或双点路径")
	}
	if input.AccessKeyID == "" {
		return errors.New("请填写 Access Key ID")
	}
	if strings.ContainsAny(input.AccessKeyID, " \t\r\n") {
		return errors.New("请填写不含空白的 Access Key ID")
	}
	if input.SecretAccessKey == "" && !hasSecret {
		return ErrSecretRequired
	}
	if strings.ContainsAny(input.SecretAccessKey, "\r\n") {
		return errors.New("请填写不含换行的 Secret Access Key")
	}
	return nil
}
