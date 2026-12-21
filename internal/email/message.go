package email

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// message builds a multipart/alternative message with a text and an escaped HTML body.
func message(formatter *format.Service, from *mail.Address, recipients []*mail.Address, entry record.Entry) string {
	boundary := "vloggo-" + strings.ReplaceAll(entry.EventID, "-", "")
	if len(boundary) < 12 {
		boundary = "vloggo-message"
	}
	to := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		to = append(to, recipient.String())
	}
	subject := mime.QEncoding.Encode("utf-8", fmt.Sprintf("[%s] %s - %s", entry.Level, entry.Client, entry.Code))
	textBody, htmlBody := bodies(formatter, entry)
	headers := []string{
		"From: " + from.String(),
		"To: " + strings.Join(to, ", "),
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + strconv.Quote(boundary),
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" +
		"--" + boundary + "\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + textBody + "\r\n" +
		"--" + boundary + "\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + htmlBody + "\r\n" +
		"--" + boundary + "--\r\n"
}

func bodies(formatter *format.Service, entry record.Entry) (string, string) {
	timestamp := entry.Timestamp
	if parsed, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil {
		timestamp = formatter.Date(parsed) + " " + formatter.Timezone
	}
	fields := [][2]string{
		{"Event ID", entry.EventID},
		{"Timestamp", timestamp},
		{"Application", entry.Client},
		{"Level", entry.Level},
		{"Code", entry.Code},
		{"Caller", entry.Caller},
		{"Message", entry.Message},
	}
	var text strings.Builder
	var htmlBody strings.Builder
	fmt.Fprintf(&htmlBody, "<h2>%s: %s</h2><p>%s</p><dl>", htmlEscape(entry.Level), htmlEscape(entry.Client), htmlEscape(entry.Message))
	for _, field := range fields {
		fmt.Fprintf(&text, "%s: %s\n", field[0], field[1])
		if field[0] == "Message" {
			continue
		}
		fmt.Fprintf(&htmlBody, "<dt><strong>%s</strong></dt><dd>%s</dd>", htmlEscape(field[0]), htmlEscape(field[1]))
	}
	htmlBody.WriteString("</dl>")
	if entry.Context != nil || entry.Data != nil || entry.Error != nil {
		details := map[string]any{}
		if len(entry.Context) > 0 {
			details["context"] = entry.Context
		}
		if len(entry.Data) > 0 {
			details["data"] = entry.Data
		}
		if len(entry.Error) > 0 {
			details["error"] = entry.Error
		}
		encoded, err := json.MarshalIndent(details, "", "  ")
		if err != nil {
			encoded = []byte("[details unavailable]")
		}
		text.WriteString("\nDetails\n")
		text.Write(encoded)
		fmt.Fprintf(&htmlBody, "<h3>Details</h3><pre>%s</pre>", htmlEscape(string(encoded)))
	}
	return text.String(), "<!doctype html><html><body>" + htmlBody.String() + "</body></html>"
}

func htmlEscape(value string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&#39;").Replace(value)
}
