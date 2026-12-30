package config

import (
	"strings"
	"testing"
)

func TestCallbackMarkerIsIndependentOfSigningSecret(t *testing.T) {
	for k, v := range map[string]string{
		"APP_ID": "game", "APP_SECRET": strings.Repeat("x", 32), "PAYOUT_PAUSED": "false",
		"PAYOUT_DRIVER": "mock", "CALLBACK_KEY": "fixed-test-marker",
		"CALLBACK_URL": "https://game.example/notify", "CALLBACK_ALLOWED_HOSTS": "game.example",
		"MAX_USDT_PER_ORDER": "1", "MAX_USDT_PER_MINUTE": "2", "MAX_USDT_PER_DAY": "3",
	} {
		t.Setenv(k, v)
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CALLBACK_KEY", strings.Repeat("x", 32))
	if _, err := Load(); err == nil {
		t.Fatal("must not send signing secret as callback marker")
	}
}
