// Package vloggo is a structured logger that writes each event to the console, daily text and
// JSONL files, remote log receivers over HTTP (OTLP or JSON lines) and, for FATAL events, email.
//
// Every event has a level, a stable code, a message, the caller, a random event ID, a UTC
// timestamp and optional context, data and error fields. Values are copied and redacted before
// they reach any output.
//
//	logger, err := vloggo.New("api", vloggo.WithRedact("password"))
//	if err != nil {
//		return err
//	}
//	defer logger.Close(context.Background())
//	logger.Child(vloggo.Data{"requestId": id}).Info("HTTP_START", "request received")
package vloggo
