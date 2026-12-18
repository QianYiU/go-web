// Package mail provides SMTP delivery and queued mail with recipient checkpoints.
package mail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	stdmail "net/mail"
	"net/textproto"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/idna"
)

var (
	ErrDisabled = errors.New("SMTP email delivery is disabled")
	ErrClosed   = errors.New("SMTP email delivery is closed")
)

const (
	preferredHeaderLineLength = 78
	maxHeaderLineLength       = 998
)

type Message struct {
	To      []string          `json:"to,omitempty"`
	Cc      []string          `json:"cc,omitempty"`
	Bcc     []string          `json:"bcc,omitempty"`
	ReplyTo string            `json:"replyTo,omitempty"`
	Subject string            `json:"subject"`
	Text    string            `json:"text,omitempty"`
	HTML    string            `json:"html,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type RecipientFailure struct {
	Recipient    string `json:"recipient"`
	Stage        string `json:"stage,omitempty"`
	ResponseCode int    `json:"responseCode,omitempty"`
}

type Result struct {
	MessageID string
	Accepted  []string
	Rejected  []RecipientFailure
}

type validatedMessage struct {
	Message
	to, cc, replyTo []*stdmail.Address
	recipients      []string
}

func validateMessage(m Message) (validatedMessage, error) {
	if strings.TrimSpace(m.Subject) == "" || !validHeaderValue(m.Subject) {
		return validatedMessage{}, errors.New("email subject is required and must fit on one logical line")
	}
	if m.Text == "" && m.HTML == "" {
		return validatedMessage{}, errors.New("email text or HTML is required")
	}
	var v validatedMessage
	v.Message = m
	var bcc []*stdmail.Address
	var err error
	for _, group := range []struct {
		field  string
		values []string
		dest   *[]*stdmail.Address
	}{
		{"To", m.To, &v.to},
		{"Cc", m.Cc, &v.cc},
		{"Bcc", m.Bcc, &bcc},
		{"Reply-To", []string{m.ReplyTo}, &v.replyTo},
	} {
		*group.dest, err = addresses(group.values)
		if err != nil {
			return validatedMessage{}, fmt.Errorf("invalid email %s address", group.field)
		}
	}
	seen := make(map[string]struct{})
	for _, group := range [][]*stdmail.Address{v.to, v.cc, bcc} {
		for _, address := range group {
			envelope := mailbox(address.Address)
			key := recipientKey(envelope)
			if _, ok := seen[key]; !ok {
				v.recipients = append(v.recipients, envelope)
				seen[key] = struct{}{}
			}
		}
	}
	if len(v.recipients) == 0 {
		return validatedMessage{}, errors.New("at least one email recipient is required")
	}
	for name, value := range m.Headers {
		if !validCustomHeader(name) || !validHeaderValue(value) {
			return validatedMessage{}, errors.New("invalid custom email header")
		}
	}
	return v, nil
}

func addresses(values []string) ([]*stdmail.Address, error) {
	var all []*stdmail.Address
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		if !validHeaderValue(value) {
			return nil, errors.New("invalid email address")
		}
		parsed, err := stdmail.ParseAddressList(value)
		if err != nil {
			return nil, err
		}
		for _, address := range parsed {
			if !validHeaderValue(address.Address) || !validHeaderValue(address.Name) {
				return nil, errors.New("invalid email address")
			}
			mailbox, err := asciiDomain(address.Address)
			if err != nil {
				return nil, err
			}
			address.Address = mailbox
		}
		all = append(all, parsed...)
	}
	return all, nil
}

func asciiDomain(address string) (string, error) {
	at := strings.LastIndexByte(address, '@')
	if at < 1 || at == len(address)-1 {
		return "", errors.New("invalid email domain")
	}
	domain := address[at+1:]
	if strings.HasPrefix(domain, "[") && strings.HasSuffix(domain, "]") {
		return address, nil
	}
	ascii, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		return "", errors.New("invalid email domain")
	}
	return address[:at+1] + ascii, nil
}

// SMTP domains are case-insensitive. Local parts may distinguish case.
func recipientKey(address string) string {
	at := strings.LastIndexByte(address, '@')
	return address[:at+1] + strings.ToLower(address[at+1:])
}

func validHeaderValue(value string) bool {
	for _, r := range value {
		if (r < ' ' && r != '\t') || (r >= 127 && r <= 159) {
			return false
		}
	}
	return true
}

func validCustomHeader(name string) bool {
	if len(name) >= maxHeaderLineLength {
		return false
	}
	switch strings.ToLower(name) {
	case "", "from", "sender", "to", "cc", "bcc", "reply-to", "date", "message-id", "subject",
		"mime-version", "content-type", "content-transfer-encoding", "return-path", "resent-bcc":
		return false
	}
	for _, r := range name {
		if r < '!' || r > '~' || r == ':' {
			return false
		}
	}
	return true
}

func formatAddresses(addresses []*stdmail.Address) string {
	formatted := make([]string, len(addresses))
	for i, address := range addresses {
		if address.Name == "" {
			formatted[i] = mailbox(address.Address)
		} else {
			formatted[i] = formatNamedAddress(address)
		}
	}
	return strings.Join(formatted, ", ")
}

func formatNamedAddress(address *stdmail.Address) string {
	if hasLongHeaderWord(address.Name) {
		return encodeHeaderText(mime.BEncoding, address.Name) + " <" + mailbox(address.Address) + ">"
	}
	return address.String()
}

func hasLongHeaderWord(value string) bool {
	length := 0
	for i := range len(value) {
		if value[i] == ' ' || value[i] == '\t' {
			length = 0
		} else {
			length++
			if length >= preferredHeaderLineLength {
				return true
			}
		}
	}
	return false
}

func encodeHeaderText(encoding mime.WordEncoder, value string) string {
	encoded := encoding.Encode("utf-8", value)
	if encoded != value || !hasLongHeaderWord(value) {
		return encoded
	}
	// Go's MIME encoder leaves printable ASCII unchanged. Encode long ASCII
	// words explicitly so they have legal folding points and decode unchanged.
	const chunkSize = 45 // 60 base64 characters plus 12 for the encoded-word syntax
	var words []string
	for len(value) > 0 {
		size := min(len(value), chunkSize)
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(value[:size]))+"?=")
		value = value[size:]
	}
	return strings.Join(words, " ")
}

func writeFoldedHeader(data *bytes.Buffer, field, value string) error {
	if value == "" {
		return nil
	}
	line := field + ": " + value
	for len(line) > preferredHeaderLineLength {
		// Keep the original whitespace after the fold. A continuation always
		// starts at index zero, which cannot serve as its next folding point.
		split := strings.LastIndexAny(line[:preferredHeaderLineLength+1], " \t")
		if split <= 0 {
			split = strings.IndexAny(line[preferredHeaderLineLength+1:], " \t")
			if split < 0 {
				break
			}
			split += preferredHeaderLineLength + 1
		}
		if split > maxHeaderLineLength {
			return errors.New("email header line is too long")
		}
		data.WriteString(line[:split])
		data.WriteString("\r\n")
		line = line[split:]
	}
	if len(line) > maxHeaderLineLength {
		return errors.New("email header line is too long")
	}
	data.WriteString(line)
	data.WriteString("\r\n")
	return nil
}

type preparedMessage struct {
	id   string
	data []byte
}

func compose(v validatedMessage, from, defaultReplyTo *stdmail.Address) (preparedMessage, error) {
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	id := "<" + uuid.NewString() + "@" + strings.ToLower(domain) + ">"
	var data bytes.Buffer
	reply := v.replyTo
	if len(reply) == 0 && defaultReplyTo != nil {
		reply = []*stdmail.Address{defaultReplyTo}
	}
	for _, header := range []struct{ field, value string }{
		{"From", formatNamedAddress(from)},
		{"To", formatAddresses(v.to)},
		{"Cc", formatAddresses(v.cc)},
		{"Reply-To", formatAddresses(reply)},
		{"Subject", encodeHeaderText(mime.QEncoding, v.Subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", id},
		{"MIME-Version", "1.0"},
	} {
		if err := writeFoldedHeader(&data, header.field, header.value); err != nil {
			return preparedMessage{}, err
		}
	}
	names := make([]string, 0, len(v.Headers))
	for name := range v.Headers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value := encodeHeaderText(mime.QEncoding, v.Headers[name])
		if err := writeFoldedHeader(&data, textproto.CanonicalMIMEHeaderKey(name), value); err != nil {
			return preparedMessage{}, err
		}
	}
	if v.Text != "" && v.HTML != "" {
		writer := multipart.NewWriter(&data)
		contentType := mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": writer.Boundary()})
		if err := writeFoldedHeader(&data, "Content-Type", contentType); err != nil {
			return preparedMessage{}, err
		}
		data.WriteString("\r\n")
		for _, part := range []struct{ kind, body string }{{"text/plain", v.Text}, {"text/html", v.HTML}} {
			header := textproto.MIMEHeader{
				"Content-Type":              {part.kind + "; charset=utf-8"},
				"Content-Transfer-Encoding": {"quoted-printable"},
			}
			out, err := writer.CreatePart(header)
			if err != nil {
				return preparedMessage{}, err
			}
			encoded := quotedprintable.NewWriter(out)
			if _, err := encoded.Write([]byte(part.body)); err != nil {
				return preparedMessage{}, err
			}
			if err := encoded.Close(); err != nil {
				return preparedMessage{}, err
			}
		}
		if err := writer.Close(); err != nil {
			return preparedMessage{}, err
		}
	} else {
		kind, body := "text/plain", v.Text
		if body == "" {
			kind, body = "text/html", v.HTML
		}
		fmt.Fprintf(&data, "Content-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", kind)
		encoded := quotedprintable.NewWriter(&data)
		if _, err := encoded.Write([]byte(body)); err != nil {
			return preparedMessage{}, err
		}
		if err := encoded.Close(); err != nil {
			return preparedMessage{}, err
		}
	}
	return preparedMessage{id: id, data: data.Bytes()}, nil
}
