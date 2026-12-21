package email

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode"
)

// Validate reports the first missing or invalid SMTP setting.
func Validate(smtp SMTP) error {
	if strings.TrimSpace(smtp.Host) == "" || hasControl(smtp.Host) {
		return errors.New("host is required")
	}
	if smtp.Port < 1 || smtp.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if strings.TrimSpace(smtp.Username) == "" || hasControl(smtp.Username) {
		return errors.New("username is required")
	}
	if strings.TrimSpace(smtp.Password) == "" || hasControl(smtp.Password) {
		return errors.New("password is required")
	}
	if strings.TrimSpace(smtp.From) == "" || hasControl(smtp.From) {
		return errors.New("from address is required")
	}
	if len(smtp.To) == 0 {
		return errors.New("at least one recipient is required")
	}
	if _, err := mail.ParseAddress(smtp.From); err != nil {
		return fmt.Errorf("invalid from address: %w", err)
	}
	for _, address := range smtp.To {
		if hasControl(address) {
			return errors.New("invalid recipient address")
		}
		if _, err := mail.ParseAddress(address); err != nil {
			return fmt.Errorf("invalid recipient address: %w", err)
		}
	}
	return nil
}

// Empty reports whether no server, credential or address is set.
func Empty(smtp SMTP) bool {
	return smtp.Host == "" && smtp.Port == 0 && smtp.Username == "" && smtp.Password == "" &&
		smtp.From == "" && len(smtp.To) == 0
}

func hasControl(value string) bool {
	return strings.IndexFunc(value, unicode.IsControl) >= 0
}
