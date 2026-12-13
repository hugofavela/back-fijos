package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings for the receipt analyzer service.
type Config struct {
	Port                  string
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	IdleTimeout           time.Duration
	MaxConcurrentRequests int

	MaxUploadBytes    int64
	ImageMaxDimension int
	ImageJPEGQuality  int

	OpenRouterAPIKey      string
	OpenRouterBaseURL     string
	OpenRouterModel       string
	OpenRouterTimeout     time.Duration
	OpenRouterHTTPReferer string
	OpenRouterAppTitle    string

	CORSAllowedOrigins string
	FirebaseProjectID  string
	FirestoreDatabase  string
	ReceiptDailyLimit  int
	ReceiptAllowedUIDs map[string]bool
}

// Load reads an optional .env file (without overriding existing OS env vars)
// and parses all service configuration values with safe defaults.
func Load(envPath string) (Config, error) {
	if envPath != "" {
		if err := loadDotEnv(envPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("load %s: %w", envPath, err)
		}
	}

	cfg := Config{
		Port:                  getEnv("PORT", "8080"),
		ReadTimeout:           getEnvDuration("READ_TIMEOUT", 15*time.Second),
		WriteTimeout:          getEnvDuration("WRITE_TIMEOUT", 90*time.Second),
		IdleTimeout:           getEnvDuration("IDLE_TIMEOUT", 60*time.Second),
		MaxConcurrentRequests: getEnvInt("MAX_CONCURRENT_REQUESTS", 16),

		MaxUploadBytes:    getEnvInt64("MAX_UPLOAD_BYTES", 5<<20),
		ImageMaxDimension: getEnvInt("IMAGE_MAX_DIMENSION", 1600),
		ImageJPEGQuality:  getEnvInt("IMAGE_JPEG_QUALITY", 82),

		OpenRouterAPIKey:      strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")),
		OpenRouterBaseURL:     strings.TrimRight(getEnv("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1"), "/"),
		OpenRouterModel:       getEnv("OPENROUTER_MODEL", "openai/gpt-6-luna"),
		OpenRouterTimeout:     getEnvDuration("OPENROUTER_TIMEOUT", 60*time.Second),
		OpenRouterHTTPReferer: getEnv("OPENROUTER_HTTP_REFERER", "http://localhost:8080"),
		OpenRouterAppTitle:    getEnv("OPENROUTER_APP_TITLE", "Receipt Analyzer API"),

		CORSAllowedOrigins: getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000"),
		FirebaseProjectID:  getEnv("FIREBASE_PROJECT_ID", "gen-lang-client-0990066366"),
		FirestoreDatabase:  getEnv("RECEIPT_FIRESTORE_DATABASE", "ai-studio-controldegastosf-a3fcc06e-8857-4e81-9c89-03d592b93ea1"),
		ReceiptDailyLimit:  getEnvInt("RECEIPT_DAILY_LIMIT", 30),
	}

	if raw := os.Getenv("RECEIPT_ALLOWED_UIDS"); raw != "" {
		cfg.ReceiptAllowedUIDs = make(map[string]bool)
		for _, value := range strings.Split(raw, ",") {
			uid := strings.TrimSpace(value)
			if uid == "" || strings.ContainsAny(uid, "/*") {
				return Config{}, errors.New("invalid RECEIPT_ALLOWED_UIDS")
			}
			cfg.ReceiptAllowedUIDs[uid] = true
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate verifies required fields and sane bounds.
func (c Config) Validate() error {
	host, err := url.Parse(c.OpenRouterBaseURL)
	if err != nil || host.Hostname() == "" || host.User != nil || host.RawQuery != "" || host.Fragment != "" ||
		(host.Scheme != "https" && !(host.Scheme == "http" && (host.Hostname() == "localhost" || host.Hostname() == "127.0.0.1" || host.Hostname() == "::1"))) {
		return errors.New("OPENROUTER_BASE_URL requires HTTPS outside loopback")
	}
	authEmulator := os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != ""
	dbEmulator := os.Getenv("FIRESTORE_EMULATOR_HOST") != ""
	if authEmulator != dbEmulator {
		return errors.New("configure both Firebase emulators together")
	}
	if os.Getenv("RAILWAY_PROJECT_ID") != "" || os.Getenv("K_SERVICE") != "" {
		if authEmulator || strings.Contains(c.CORSAllowedOrigins, "*") {
			return errors.New("hosted deployments forbid Firebase emulators and wildcard CORS")
		}
	}
	if c.ReadTimeout <= 0 || c.WriteTimeout <= 0 || c.IdleTimeout <= 0 || c.OpenRouterTimeout <= 0 {
		return errors.New("timeouts must be positive")
	}
	if c.ReceiptDailyLimit <= 0 {
		return errors.New("RECEIPT_DAILY_LIMIT must be positive")
	}
	if c.OpenRouterAPIKey == "" {
		return errors.New("OPENROUTER_API_KEY is required")
	}
	if c.OpenRouterModel == "" {
		return errors.New("OPENROUTER_MODEL is required")
	}
	if c.MaxUploadBytes <= 0 || c.MaxUploadBytes > 32<<20 {
		return errors.New("MAX_UPLOAD_BYTES must be positive and at most 32 MiB")
	}
	if c.ImageMaxDimension < 256 {
		return errors.New("IMAGE_MAX_DIMENSION must be at least 256")
	}
	if c.ImageJPEGQuality < 40 || c.ImageJPEGQuality > 100 {
		return errors.New("IMAGE_JPEG_QUALITY must be between 40 and 100")
	}
	if c.MaxConcurrentRequests <= 0 {
		return errors.New("MAX_CONCURRENT_REQUESTS must be positive")
	}
	return nil
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			continue
		}
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
	return scanner.Err()
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}
