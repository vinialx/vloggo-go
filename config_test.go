package vloggo

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	t.Setenv("CLIENT_NAME", "")
	logger := newTestLogger(t, "api", WithOutputs(Outputs{Console: true, Text: false}))
	cfg := logger.Config()
	if cfg.Level != LevelInfo || cfg.Format.Console != ConsoleText || cfg.Notify {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Rotation != (Rotation{RetentionDays: 31, MaxFileSize: DefaultMaxFileSize, MaxTotalSize: DefaultMaxTotalSize}) {
		t.Fatalf("rotation defaults: %+v", cfg.Rotation)
	}
	if cfg.Throttle != DefaultThrottle || cfg.NotificationTimeout != DefaultNotificationTimeout || cfg.RetryDelay != DefaultRetryDelay {
		t.Fatalf("notification defaults: %+v", cfg)
	}
	if cfg.Directory != DefaultDirectory("api") {
		t.Fatalf("directory = %+v, want %+v", cfg.Directory, DefaultDirectory("api"))
	}
	defaults := defaultConfig("api")
	if defaults.Outputs != (Outputs{Console: true, Text: true}) {
		t.Fatalf("output defaults: %+v", defaults.Outputs)
	}
}

func TestClientNameEnvironmentDefault(t *testing.T) {
	t.Setenv("CLIENT_NAME", "worker")
	if got := newTestLogger(t, "", WithOutputs(Outputs{})).Config().Client; got != "worker" {
		t.Fatalf("CLIENT_NAME default = %q; want worker", got)
	}
	if got := newTestLogger(t, "explicit", WithOutputs(Outputs{})).Config().Client; got != "explicit" {
		t.Fatalf("explicit client was overridden by the environment: %q", got)
	}
}

func TestDefaultDirectoriesFollowClientRename(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "json")
	logger := newTestLogger(t, "before", WithOutputs(Outputs{}), WithDirectory(Paths{JSON: custom}))
	if err := logger.Update(WithClient("after")); err != nil {
		t.Fatal(err)
	}
	paths := logger.Config().Directory
	if paths.Text != DefaultDirectory("after").Text || paths.JSON != custom {
		t.Fatalf("directories after rename: %+v", paths)
	}
}

func TestValidationRejectsInvalidOptions(t *testing.T) {
	for _, test := range []struct {
		name   string
		option Option
	}{
		{"negative throttle", WithThrottle(-time.Second)},
		{"invalid timezone", WithFormat(Format{Timezone: "Mars/Olympus"})},
		{"invalid level", WithLevel("TRACE")},
		{"invalid file size", WithRotation(Rotation{MaxFileSize: -1})},
		{"invalid console format", WithConsoleFormat("xml")},
		{"zero notification timeout", WithNotificationTimeout(0)},
		{"empty redaction path", WithRedact("password", " ")},
		{"unsafe client with default directories", WithClient("../escape")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			if _, err := New("invalid", WithOutputs(Outputs{}), test.option); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestInputExplicitZeroAndEmptyValuesFail(t *testing.T) {
	for _, test := range []struct {
		name  string
		input ConfigInput
	}{
		{"zero retention", ConfigInput{Rotation: &RotationInput{RetentionDays: ptr(0)}}},
		{"zero file size", ConfigInput{Rotation: &RotationInput{MaxFileSize: ptr(int64(0))}}},
		{"empty timezone", ConfigInput{Format: &FormatInput{Timezone: ptr("")}}},
		{"empty directory", ConfigInput{Directory: &PathsInput{Text: ptr("")}}},
		{"empty client", ConfigInput{Client: ptr("")}},
		{"empty level", ConfigInput{Level: ptr(Level(""))}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			test.input.Outputs = &OutputsInput{Console: ptr(false), Text: ptr(false)}
			if _, err := NewFromInput(test.input); err == nil {
				t.Fatal("expected an explicit invalid value to fail validation")
			}
		})
	}
}

func TestInputFromJSON(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var input ConfigInput
	err := json.Unmarshal([]byte(`{
		"client": "from-json",
		"level": "warn",
		"outputs": {"text": false, "json": true},
		"format": {"timezone": "UTC", "console": "json"},
		"throttle": "1m",
		"retryDelay": 250,
		"smtp": {"port": 465, "socketTimeout": "3s"}
	}`), &input)
	if err != nil {
		t.Fatal(err)
	}
	logger, err := NewFromInput(input)
	if err != nil {
		t.Fatal(err)
	}
	cfg := logger.Config()
	if cfg.Client != "from-json" || cfg.Level != LevelWarn || cfg.Outputs != (Outputs{Console: true, JSON: true}) {
		t.Fatalf("decoded config: %+v", cfg)
	}
	if cfg.Format != (Format{Timezone: "UTC", Console: ConsoleJSON}) || cfg.Throttle != time.Minute || cfg.RetryDelay != 250*time.Millisecond {
		t.Fatalf("decoded format or durations: %+v", cfg)
	}
	if !cfg.SMTP.Secure || cfg.SMTP.SocketTimeout != 3*time.Second || cfg.SMTP.ConnectionTimeout != DefaultSMTPTimeout {
		t.Fatalf("decoded SMTP: %+v", cfg.SMTP)
	}
	var bad ConfigInput
	if err := json.Unmarshal([]byte(`{"throttle": "soon"}`), &bad); err == nil {
		t.Fatal("invalid duration decoded")
	}
}

func TestNotifyFalseSkipsEnvironmentAndNotifyTrueLoadsIt(t *testing.T) {
	setSMTPEnv(t, map[string]string{
		"SMTP_HOST": "smtp.example.test", "SMTP_PORT": "465", "SMTP_USERNAME": "user",
		"SMTP_PASSWORD": "secret", "SMTP_FROM": "logs@example.test", "SMTP_TO": "ops@example.test, dev@example.test",
	})
	disabled := newTestLogger(t, "disabled", WithOutputs(Outputs{}), WithNotify(false)).Config()
	if disabled.Notify || disabled.SMTP.Host != "" {
		t.Fatalf("notify=false loaded the SMTP environment: %+v", disabled.SMTP)
	}
	enabled := newTestLogger(t, "enabled", WithOutputs(Outputs{}), WithNotify(true)).Config()
	if !enabled.Notify || enabled.SMTP.Host != "smtp.example.test" || !enabled.SMTP.Secure || len(enabled.SMTP.To) != 2 {
		t.Fatalf("notify=true did not load the SMTP environment: %+v", enabled.SMTP)
	}
	inferred := newTestLogger(t, "inferred", WithOutputs(Outputs{})).Config()
	if !inferred.Notify {
		t.Fatal("complete SMTP environment did not enable notifications")
	}
}

func TestPartialSMTPEnvironmentStaysQuietUnlessRequired(t *testing.T) {
	setSMTPEnv(t, map[string]string{"SMTP_HOST": "smtp.example.test", "SMTP_PORT": "587"})
	errs := &syncBuffer{}
	optional := newTestLogger(t, "optional", WithOutputs(Outputs{Console: true}), WithConsoleWriters(nil, errs))
	if optional.Config().Notify || errs.String() != "" {
		t.Fatalf("partial optional SMTP configuration was not silent: %q", errs.String())
	}
	newTestLogger(t, "required", WithOutputs(Outputs{Console: true}), WithConsoleWriters(nil, errs), WithNotify(true))
	if errs.String() == "" {
		t.Fatal("required notifications with missing SMTP fields were not reported")
	}
}

// setSMTPEnv sets every SMTP_* variable, empty unless given in values.
func setSMTPEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for _, key := range []string{"SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_FROM", "SMTP_TO", "SMTP_SECURE"} {
		t.Setenv(key, values[key])
	}
}
