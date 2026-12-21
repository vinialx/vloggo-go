package vloggo

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSMTPMissingSettingsAreReportedOnce(t *testing.T) {
	setSMTPEnv(t, nil)
	errs := &syncBuffer{}
	logger := newTestLogger(t, "smtp-invalid",
		WithOutputs(Outputs{Console: true}), WithConsoleWriters(nil, errs), WithNotify(true))
	logger.Fatal("MISSING_SMTP", "continues to log")
	if err := logger.Update(WithLevel(LevelDebug)); err != nil {
		t.Fatal(err)
	}
	captured := errs.String()
	if count := strings.Count(captured, "[SMTP_CONFIG]"); count != 1 {
		t.Fatalf("expected one SMTP diagnostic, got %d: %s", count, captured)
	}
	if !strings.Contains(captured, "MISSING_SMTP") {
		t.Fatal("invalid SMTP configuration stopped normal logging")
	}
}

func TestSMTPMessageIsEscapedRedactedAndCorrelated(t *testing.T) {
	server := newFakeSMTP(t, 0, false)
	smtp := fakeSMTPConfig(server.port())
	smtp.From = `Logs <logger@example.test>`
	logger := newTestLogger(t, "smtp-valid",
		WithOutputs(Outputs{}), WithNotify(true), WithThrottle(0), WithSMTP(smtp), WithRedact("password"))

	logger.Fatal("<SCRIPT>", "<img src=x onerror=alert(1)>", Data{"password": "do-not-send", "requestId": "req-9"})
	message := <-server.messages
	if !strings.Contains(message, `"Logs" <logger@example.test>`) || !strings.Contains(message, "Content-Type: text/plain") || !strings.Contains(message, "Content-Type: text/html") {
		t.Fatalf("SMTP message lacks the sender or the alternatives: %s", message)
	}
	htmlMessage := strings.SplitN(message, "Content-Type: text/html; charset=UTF-8", 2)
	if len(htmlMessage) != 2 || !strings.Contains(htmlMessage[1], "&lt;img src=x onerror=alert(1)&gt;") || strings.Contains(htmlMessage[1], "<p><img src=x") {
		t.Fatalf("email HTML was not escaped: %s", message)
	}
	if !strings.Contains(message, "[REDACTED]") || strings.Contains(message, "do-not-send") || !strings.Contains(message, "req-9") {
		t.Fatalf("email details were not redacted or correlated: %s", message)
	}
	if !regexp.MustCompile(`Event ID: [0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`).MatchString(message) {
		t.Fatalf("email does not include the event UUID: %s", message)
	}
}

func TestSMTPThrottlesConcurrentDeliveryAndRetriesAfterFailure(t *testing.T) {
	server := newFakeSMTP(t, 120*time.Millisecond, false)
	logger := newTestLogger(t, "smtp-concurrent",
		WithOutputs(Outputs{}), WithNotify(true), WithThrottle(5*time.Second), WithSMTP(fakeSMTPConfig(server.port())))
	finished := make(chan struct{}, 2)
	go func() { logger.Fatal("ONE", "first"); finished <- struct{}{} }()
	go func() { logger.Fatal("TWO", "second"); finished <- struct{}{} }()
	<-finished
	<-finished
	if got := server.deliveries.Load(); got != 1 {
		t.Fatalf("concurrent fatals sent %d emails; want one", got)
	}
	if err := logger.Update(WithLevel(LevelWarn)); err != nil {
		t.Fatal(err)
	}
	logger.Fatal("AFTER_UPDATE", "successful delivery remains throttled")
	if got := server.deliveries.Load(); got != 1 {
		t.Fatalf("configuration update reset the throttle: got %d deliveries", got)
	}

	retrying := newFakeSMTP(t, 0, true)
	logger = newTestLogger(t, "smtp-retry",
		WithOutputs(Outputs{}), WithNotify(true), WithThrottle(0), WithRetryDelay(80*time.Millisecond),
		WithSMTP(fakeSMTPConfig(retrying.port())))
	if err := logger.FatalContext(context.Background(), "FAIL_FIRST", "temporary fail"); err == nil {
		t.Fatal("first SMTP failure was not returned")
	}
	if err := logger.FatalContext(context.Background(), "TOO_SOON", "suppressed"); err != nil {
		t.Fatalf("retry delay should suppress without error: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := logger.FatalContext(context.Background(), "RETRY", "send again"); err != nil {
		t.Fatalf("retry after the delay failed: %v", err)
	}
	if got := retrying.deliveries.Load(); got != 2 {
		t.Fatalf("got %d SMTP delivery attempts; want 2", got)
	}
}

func TestSMTPUpdatePreservesInFlightGuard(t *testing.T) {
	server := newFakeSMTP(t, 150*time.Millisecond, false)
	logger := newTestLogger(t, "smtp-update-flight",
		WithOutputs(Outputs{}), WithNotify(true), WithThrottle(0), WithSMTP(fakeSMTPConfig(server.port())))
	finished := make(chan struct{})
	go func() {
		logger.Fatal("FIRST", "delivery in flight")
		close(finished)
	}()
	deadline := time.Now().Add(time.Second)
	for server.deliveries.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if server.deliveries.Load() == 0 {
		t.Fatal("first SMTP attempt did not reach the server")
	}
	if err := logger.Update(WithLevel(LevelDebug)); err != nil {
		t.Fatal(err)
	}
	logger.Fatal("SECOND", "must be suppressed while the first is active")
	<-finished
	if got := server.deliveries.Load(); got != 1 {
		t.Fatalf("update allowed an overlapping SMTP attempt: got %d deliveries", got)
	}
}

func TestSMTPNotificationTimeoutAndRequireTLS(t *testing.T) {
	server := newFakeSMTP(t, 300*time.Millisecond, false)
	logger := newTestLogger(t, "smtp-timeout",
		WithOutputs(Outputs{}), WithNotify(true), WithNotificationTimeout(50*time.Millisecond),
		WithThrottle(0), WithSMTP(fakeSMTPConfig(server.port())))
	started := time.Now()
	if err := logger.FatalContext(context.Background(), "TIMEOUT", "server delays response"); err == nil {
		t.Fatal("expected a notification timeout error")
	}
	if elapsed := time.Since(started); elapsed >= 250*time.Millisecond {
		t.Fatalf("notification timeout took %s; want under 250ms", elapsed)
	}

	server = newFakeSMTP(t, 0, false)
	smtp := fakeSMTPConfig(server.port())
	smtp.RequireTLS = true
	logger = newTestLogger(t, "smtp-require-tls", WithOutputs(Outputs{}), WithNotify(true), WithThrottle(0), WithSMTP(smtp))
	err := logger.FatalContext(context.Background(), "TLS_REQUIRED", "plain connection rejected")
	if err == nil || !strings.Contains(err.Error(), "required STARTTLS") {
		t.Fatalf("required STARTTLS was not enforced: %v", err)
	}
}

// fakeSMTP accepts any command, records each message and can fail the first delivery.
type fakeSMTP struct {
	listener   net.Listener
	delay      time.Duration
	failFirst  atomic.Bool
	deliveries atomic.Int32
	messages   chan string
}

func newFakeSMTP(t *testing.T, delay time.Duration, failFirst bool) *fakeSMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeSMTP{listener: listener, delay: delay, messages: make(chan string, 8)}
	server.failFirst.Store(failFirst)
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go server.handle(connection)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return server
}

func (server *fakeSMTP) port() int {
	return server.listener.Addr().(*net.TCPAddr).Port
}

func (server *fakeSMTP) handle(connection net.Conn) {
	defer func() { _ = connection.Close() }()
	reader := bufio.NewReader(connection)
	writer := bufio.NewWriter(connection)
	write := func(value string) bool {
		if _, err := fmt.Fprint(writer, value+"\r\n"); err != nil {
			return false
		}
		return writer.Flush() == nil
	}
	if !write("220 test SMTP ready") {
		return
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		switch strings.ToUpper(strings.Fields(strings.TrimSpace(line))[0]) {
		case "EHLO", "HELO":
			if !write("250-localhost") || !write("250 SIZE 10485760") {
				return
			}
		case "AUTH":
			if !write("235 authentication accepted") {
				return
			}
		case "DATA":
			if !write("354 end with dot") || !server.receive(reader, write) {
				return
			}
		case "QUIT":
			write("221 bye")
			return
		default:
			if !write("250 command accepted") {
				return
			}
		}
	}
}

// receive reads one message body after DATA and answers it.
func (server *fakeSMTP) receive(reader *bufio.Reader, write func(string) bool) bool {
	var body strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return false
		}
		if line == ".\r\n" {
			break
		}
		body.WriteString(strings.TrimPrefix(line, "."))
	}
	server.deliveries.Add(1)
	if server.delay > 0 {
		time.Sleep(server.delay)
	}
	server.messages <- body.String()
	if server.failFirst.CompareAndSwap(true, false) {
		return write("451 temporary error")
	}
	return write("250 message accepted")
}

func fakeSMTPConfig(port int) SMTP {
	return SMTP{
		Host: "127.0.0.1", Port: port, Username: "user", Password: "password",
		From: "logs@example.test", To: []string{"ops@example.test"},
		ConnectionTimeout: 500 * time.Millisecond, GreetingTimeout: 500 * time.Millisecond, SocketTimeout: 500 * time.Millisecond,
	}
}
