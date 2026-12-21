package vloggo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	vloggo "github.com/vinialx/vloggo-go/v3"
)

// This example writes console events only. Daily text files are enabled by default.
func Example() {
	logger, err := vloggo.New(
		"api",
		vloggo.WithOutputs(vloggo.Outputs{Console: true}),
		vloggo.WithConsoleWriters(os.Stdout, os.Stdout),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	logger.Info("APP_READY", "Service started", vloggo.Data{"port": 3000})
}

// Children add context to every event and redaction applies to it as well.
func ExampleLogger_Child() {
	var out bytes.Buffer
	logger, err := vloggo.New(
		"api",
		vloggo.WithOutputs(vloggo.Outputs{Console: true}),
		vloggo.WithConsoleFormat(vloggo.ConsoleJSON),
		vloggo.WithConsoleWriters(&out, &out),
		vloggo.WithRedact("password", "headers.authorization"),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	request := logger.Child(vloggo.Data{"requestId": "req-8f21"})
	request.Info("LOGIN", "Credentials checked", vloggo.Data{
		"user":     "ada",
		"password": "hunter2",
		"headers":  map[string]any{"authorization": "Bearer token"},
	})

	var event struct {
		Code    string         `json:"code"`
		Context map[string]any `json:"context"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &event); err != nil {
		panic(err)
	}
	fmt.Println(event.Code, event.Context["requestId"])
	fmt.Println(event.Data["password"], event.Data["headers"])
	// Output:
	// LOGIN req-8f21
	// [REDACTED] map[authorization:[REDACTED]]
}

// Errors passed as metadata become the "error" field, with their causes.
func ExampleLogger_Error() {
	var out bytes.Buffer
	logger, err := vloggo.New(
		"api",
		vloggo.WithOutputs(vloggo.Outputs{Console: true}),
		vloggo.WithConsoleFormat(vloggo.ConsoleJSON),
		vloggo.WithConsoleWriters(&out, &out),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	cause := fmt.Errorf("query users: %w", context.DeadlineExceeded)
	logger.Error("DB_FAILED", "Database query failed", vloggo.Data{"database": "primary"}, cause)

	var event struct {
		Error map[string]any `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &event); err != nil {
		panic(err)
	}
	fmt.Println(event.Error["message"])
	fmt.Println(event.Error["cause"].(map[string]any)["message"])
	// Output:
	// query users: context deadline exceeded
	// context deadline exceeded
}

// A configuration read from JSON sets only the fields it contains. Durations are strings
// such as "5s" or numbers of milliseconds.
func ExampleNewFromInput() {
	var input vloggo.ConfigInput
	err := json.Unmarshal([]byte(`{
		"client": "worker",
		"level": "warn",
		"outputs": {"text": false},
		"format": {"timezone": "UTC"},
		"throttle": "5m"
	}`), &input)
	if err != nil {
		panic(err)
	}
	logger, err := vloggo.NewFromInput(input)
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	cfg := logger.Config()
	fmt.Println(cfg.Client, cfg.Level, cfg.Outputs.Text, cfg.Format.Timezone, cfg.Throttle)
	// Output:
	// worker WARN false UTC 5m0s
}

// Update validates the whole result first; an invalid change leaves the logger as it was.
func ExampleLogger_Update() {
	logger, err := vloggo.New("api", vloggo.WithOutputs(vloggo.Outputs{}))
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	fmt.Println(logger.Update(vloggo.WithLevel("TRACE")))
	fmt.Println(logger.Update(vloggo.WithLevel(vloggo.LevelDebug)), logger.Config().Level)
	// Output:
	// level must be one of DEBUG, INFO, WARN, ERROR, FATAL
	// <nil> DEBUG
}

// Keep stdout for the program output by sending every console event to stderr.
func ExampleWithConsoleWriters() {
	logger, err := vloggo.New(
		"cli",
		vloggo.WithOutputs(vloggo.Outputs{Console: true}),
		vloggo.WithConsoleWriters(os.Stderr, os.Stderr),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Close(context.Background()) }()

	logger.Info("EXPORT_START", "Exporting records")
	fmt.Println("id,name")
	// Output:
	// id,name
}

// Close with a deadline during shutdown; it waits for the events in flight.
func ExampleLogger_Close() {
	logger, err := vloggo.New("api", vloggo.WithOutputs(vloggo.Outputs{}))
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	fmt.Println(logger.Close(ctx))
	// Output:
	// <nil>
}

// Send events as JSON lines to a receiver such as VictoriaLogs. Stats counts what each remote
// output sent, dropped and failed.
func ExampleWithRemoteOutputs() {
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer receiver.Close()

	logger, err := vloggo.New(
		"api",
		vloggo.WithOutputs(vloggo.Outputs{}),
		vloggo.WithRemoteOutputs(vloggo.RemoteOutput{
			Name:          "victorialogs",
			URL:           receiver.URL + "/insert/jsonline?_msg_field=message&_time_field=timestamp&_stream_fields=client",
			Format:        vloggo.RemoteJSONLines,
			AllowInsecure: true, // the test receiver is plain http
		}),
	)
	if err != nil {
		panic(err)
	}
	logger.Info("APP_READY", "Service started")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := logger.Close(ctx); err != nil {
		panic(err)
	}
	for _, stats := range logger.Stats() {
		fmt.Println(stats.Name, stats.Sent, stats.Dropped, stats.Failed)
	}
	// Output:
	// victorialogs 1 0 0
}
