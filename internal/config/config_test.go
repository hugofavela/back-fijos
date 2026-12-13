package config

import "testing"

func TestHostedConfiguration(t *testing.T) {
	t.Setenv("RAILWAY_PROJECT_ID", "test")
	t.Setenv("K_SERVICE", "")
	t.Setenv("OPENROUTER_API_KEY", "test")
	t.Setenv("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://example.com")
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "")
	t.Setenv("FIRESTORE_EMULATOR_HOST", "")
	t.Setenv("RECEIPT_ALLOWED_UIDS", "alice, bob")
	cfg, err := Load("")
	if err != nil || len(cfg.ReceiptAllowedUIDs) != 2 || !cfg.ReceiptAllowedUIDs["bob"] {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, val := range map[string]string{"FIREBASE_AUTH_EMULATOR_HOST": "127.0.0.1:9099", "CORS_ALLOWED_ORIGINS": "*", "OPENROUTER_BASE_URL": "http://example.com", "RECEIPT_ALLOWED_UIDS": "*", "OPENROUTER_TIMEOUT": "-1s"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, val)
			if _, err := Load(""); err == nil {
				t.Fatalf("accepted invalid %s", name)
			}
		})
	}
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "127.0.0.1:9099")
	t.Setenv("FIRESTORE_EMULATOR_HOST", "127.0.0.1:8088")
	if _, err := Load(""); err == nil {
		t.Fatal("hosted emulators enabled")
	}
}
