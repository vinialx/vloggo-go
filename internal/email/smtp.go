package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// send delivers entry in one SMTP session bounded by ctx and the socket timeout.
func send(ctx context.Context, cfg Config, entry record.Entry) error {
	smtpCfg := cfg.SMTP
	from, err := mail.ParseAddress(smtpCfg.From)
	if err != nil {
		return fmt.Errorf("invalid SMTP sender: %w", err)
	}
	recipients := make([]*mail.Address, 0, len(smtpCfg.To))
	for _, value := range smtpCfg.To {
		address, parseErr := mail.ParseAddress(value)
		if parseErr != nil {
			return fmt.Errorf("invalid SMTP recipient: %w", parseErr)
		}
		recipients = append(recipients, address)
	}
	conn, client, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	// Quit closes the session on success; these release it after a failure.
	defer func() { _ = conn.Close() }()
	defer func() { _ = client.Close() }()
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()

	deadline := func() error { return setDeadline(ctx, conn, smtpCfg.SocketTimeout) }
	if err := deadline(); err != nil {
		return err
	}
	if smtpCfg.Username != "" || smtpCfg.Password != "" {
		auth := smtp.PlainAuth("", smtpCfg.Username, smtpCfg.Password, smtpCfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP authentication failed: %w", err)
		}
	}
	if err := deadline(); err != nil {
		return err
	}
	if err := client.Mail(from.Address); err != nil {
		return fmt.Errorf("SMTP sender command failed: %w", err)
	}
	for _, recipient := range recipients {
		if err := deadline(); err != nil {
			return err
		}
		if err := client.Rcpt(recipient.Address); err != nil {
			return fmt.Errorf("SMTP recipient command failed: %w", err)
		}
	}
	if err := deadline(); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP data command failed: %w", err)
	}
	if err := deadline(); err != nil {
		_ = writer.Close()
		return err
	}
	formatter := format.New(cfg.Client, cfg.Timezone)
	if _, err := writer.Write([]byte(message(formatter, from, recipients, entry))); err != nil {
		_ = writer.Close()
		return fmt.Errorf("SMTP message write failed: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("SMTP data close failed: %w", err)
	}
	if err := deadline(); err != nil {
		return err
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("SMTP quit failed: %w", err)
	}
	return nil
}

// connect dials the server, applies implicit TLS or STARTTLS and returns the SMTP client.
func connect(ctx context.Context, cfg Config) (net.Conn, *smtp.Client, error) {
	smtpCfg := cfg.SMTP
	address := net.JoinHostPort(smtpCfg.Host, strconv.Itoa(smtpCfg.Port))
	dialer := net.Dialer{Timeout: smtpCfg.ConnectionTimeout}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, nil, fmt.Errorf("SMTP connection failed: %w", err)
	}
	tlsConfig := &tls.Config{ServerName: smtpCfg.Host, MinVersion: tls.VersionTLS12}
	if smtpCfg.Secure {
		secured := tls.Client(connection, tlsConfig)
		if deadlineErr := setDeadline(ctx, connection, smtpCfg.GreetingTimeout); deadlineErr != nil {
			_ = connection.Close()
			return nil, nil, deadlineErr
		}
		if err := secured.HandshakeContext(ctx); err != nil {
			_ = connection.Close()
			return nil, nil, fmt.Errorf("SMTP TLS handshake failed: %w", err)
		}
		connection = secured
	}
	if err := setDeadline(ctx, connection, smtpCfg.GreetingTimeout); err != nil {
		_ = connection.Close()
		return nil, nil, err
	}
	client, err := smtp.NewClient(connection, smtpCfg.Host)
	if err != nil {
		_ = connection.Close()
		return nil, nil, fmt.Errorf("SMTP greeting failed: %w", err)
	}
	fail := func(err error) (net.Conn, *smtp.Client, error) {
		_ = client.Close()
		_ = connection.Close()
		return nil, nil, err
	}
	if !smtpCfg.Secure {
		if err := setDeadline(ctx, connection, smtpCfg.GreetingTimeout); err != nil {
			return fail(err)
		}
		ok, _ := client.Extension("STARTTLS")
		if !ok && smtpCfg.RequireTLS {
			return fail(errors.New("SMTP server does not support required STARTTLS"))
		}
		if ok {
			if err := setDeadline(ctx, connection, smtpCfg.GreetingTimeout); err != nil {
				return fail(err)
			}
			if err := client.StartTLS(tlsConfig); err != nil {
				return fail(fmt.Errorf("SMTP STARTTLS failed: %w", err))
			}
		}
	}
	if smtpCfg.Debug && cfg.DebugOut != nil {
		_, _ = fmt.Fprintf(cfg.DebugOut, "[VLoggo] [%s] [SMTP] connected to %s\n", cfg.Client, address)
	}
	return connection, client, nil
}

// setDeadline sets the earlier of now+timeout and the ctx deadline, then reports ctx errors.
func setDeadline(ctx context.Context, connection net.Conn, timeout time.Duration) error {
	deadline := time.Time{}
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	if contextDeadline, ok := ctx.Deadline(); ok && (deadline.IsZero() || contextDeadline.Before(deadline)) {
		deadline = contextDeadline
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set SMTP deadline: %w", err)
	}
	return ctx.Err()
}
