package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// Subscription is one browser's push endpoint and its RFC 8291 receiver keys (unpadded base64url).
type Subscription struct{ Endpoint, P256dh, Auth string }

// Payload is the JSON the service worker reads in its push handler.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// ErrGone reports that the push service no longer knows the subscription; delete it.
var ErrGone = errors.New("push subscription is gone")

// ErrRedirected reports that the push service answered with a redirect, which is never followed.
var ErrRedirected = errors.New("push: push service answered with a redirect")

// ErrEndpoint reports that the endpoint is not on a known push service, so nothing was sent.
var ErrEndpoint = errors.New("push: endpoint is not a known push service")

// Sender delivers encrypted Web Push messages.
type Sender struct {
	keys    Keys
	subject string
	http    *http.Client
	now     func() time.Time
	allowed func(string) bool
}

// NewSender parses the VAPID configuration.
func NewSender(cfg *config.VAPID, timeout time.Duration) (*Sender, error) {
	key, pub, err := ParseKeys(cfg.PublicKey, cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	signing, err := signingKey(key)
	if err != nil {
		return nil, fmt.Errorf("push: signing key: %w", err)
	}
	return &Sender{
		keys:    Keys{Public: pub, Signing: signing},
		subject: cfg.Subject,
		http:    newClient(timeout),
		now:     time.Now,
		allowed: ServiceEndpoint,
	}, nil
}

// newClient never follows a redirect, so every request goes to the checked endpoint.
func newClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     otelhttp.NewTransport(http.DefaultTransport),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Send encrypts p for sub and posts it to the push service. 404 and 410 return ErrGone, a redirect
// returns ErrRedirected and an endpoint outside the known push services returns ErrEndpoint.
func (s *Sender) Send(ctx context.Context, sub Subscription, p Payload) error {
	if !s.allowed(sub.Endpoint) {
		return ErrEndpoint
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	cipherText, err := encrypt(sub, body, salt, ephemeral)
	if err != nil {
		return err
	}
	auth, err := authorization(s.now(), sub.Endpoint, s.keys, s.subject)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(cipherText))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "normal")
	if t := topic(p.Tag); t != "" {
		req.Header.Set("Topic", t)
	}
	req.Header.Set("Authorization", auth)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("push: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	switch code := resp.StatusCode; {
	case code == http.StatusCreated, code == http.StatusOK:
		return nil
	case code == http.StatusNotFound, code == http.StatusGone:
		return ErrGone
	case code >= 300 && code < 400:
		return ErrRedirected
	default:
		return fmt.Errorf("push: push service answered %d", code)
	}
}

// topic maps a tag to the 32 base64url characters that RFC 8030 section 5.4 allows. Hashing keeps
// distinct tags distinct, so one pending message never replaces an unrelated one.
func topic(tag string) string {
	if tag == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tag))
	return base64.RawURLEncoding.EncodeToString(sum[:24])
}
