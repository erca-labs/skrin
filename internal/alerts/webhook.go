package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Webhook formats.
const (
	FormatNtfy = "ntfy"
	FormatJSON = "json"
)

// SendTimeout bounds one delivery, from connecting to reading the answer.
const SendTimeout = 10 * time.Second

// maxAnswer is how much of the receiver's answer is read before it's dropped.
const maxAnswer = 4 << 10

// Sender posts messages to the owner's webhook. The address can hold a token
// or password, so no error it returns contains it.
type Sender struct {
	Client *http.Client
}

// NewSender returns a sender that doesn't follow redirects and gives up after SendTimeout.
func NewSender() *Sender {
	return &Sender{Client: &http.Client{
		Timeout: SendTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// DeliveryError is a failed delivery, in words that are safe to show.
type DeliveryError struct {
	Reason string
}

func (e *DeliveryError) Error() string { return e.Reason }

var (
	errUnreachable = &DeliveryError{Reason: "Could not reach the address."}
	errTimeout     = &DeliveryError{Reason: "The address didn't answer in time."}
)

// ValidAddress reports whether raw is an http or https address Skrin can post to.
func ValidAddress(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}

	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Hostname() != ""
}

// AddressHost is the part of the address the browser may see: its host,
// without any user name, password, path or query.
func AddressHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}

	return u.Host
}

// Send posts m to address in the given format.
func (s *Sender) Send(ctx context.Context, address, format string, m Message) error {
	if !ValidAddress(address) {
		return &DeliveryError{Reason: "The address isn't a valid http:// or https:// address."}
	}
	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()

	var req *http.Request
	var err error
	if format == FormatNtfy {
		req, err = ntfyRequest(ctx, strings.TrimSpace(address), m)
	} else {
		req, err = jsonRequest(ctx, strings.TrimSpace(address), m)
	}
	if err != nil {
		// http.NewRequest errors can quote the address.
		return errUnreachable
	}
	req.Header.Set("User-Agent", "Skrin")

	client := s.Client
	if client == nil {
		client = NewSender().Client
	}
	res, err := client.Do(req)
	if err != nil {
		// A *url.Error quotes the address, so only its kind is kept.
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return errTimeout
		}
		return errUnreachable
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxAnswer))

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &DeliveryError{Reason: fmt.Sprintf("The address answered with status %d.", res.StatusCode)}
	}

	return nil
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// ntfyRequest follows https://docs.ntfy.sh/publish/: the body is the
// message, and the title, priority, tags and link go in headers.
func ntfyRequest(ctx context.Context, address string, m Message) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(m.Text))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("Title", headerValue(m.Title))
	priority, tags := "high", "warning"
	switch m.State {
	case Solved:
		priority, tags = "default", "white_check_mark"
	case Test:
		priority, tags = "default", "wave"
	}
	req.Header.Set("Priority", priority)
	req.Header.Set("Tags", tags)
	if m.Link != "" {
		req.Header.Set("Click", m.Link)
	}

	return req, nil
}

// headerValue encodes non-ASCII text as RFC 2047, which ntfy reads.
func headerValue(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf || s[i] < 0x20 {
			return mime.BEncoding.Encode("UTF-8", s)
		}
	}

	return s
}

// jsonBody is the generic webhook's body. text and content make it show up
// in Slack-like and Discord-like services; the rest are stable fields.
type jsonBody struct {
	Text    string `json:"text"`
	Content string `json:"content"`
	Kind    Kind   `json:"kind"`
	State   State  `json:"state"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Time    string `json:"time"`
	URL     string `json:"url,omitempty"`
}

func jsonRequest(ctx context.Context, address string, m Message) (*http.Request, error) {
	summary := m.Title + "\n" + m.Text
	if m.Link != "" {
		summary += "\n" + m.Link
	}
	body, err := json.Marshal(jsonBody{
		Text:    summary,
		Content: summary,
		Kind:    m.Kind,
		State:   m.State,
		Title:   m.Title,
		Message: m.Text,
		Time:    m.Time.UTC().Format(time.RFC3339),
		URL:     m.Link,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	return req, nil
}
