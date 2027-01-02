package config

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var vapidKeys = []string{"VAPID_PUBLIC_KEY", "VAPID_PRIVATE_KEY", "VAPID_SUBJECT"}

// loadVAPID returns nil when neither VAPID key is set, which turns Web Push off; VAPID_SUBJECT alone is a plain
// setting and does not turn push on. A key without the other key or the subject is an error.
// The api only serves the public key to browsers, so it reads VAPID_PUBLIC_KEY alone and ignores the others.
func loadVAPID(get func(string, string) string, mode Mode) (*VAPID, []error) {
	if mode == ModeAPI {
		public := get("VAPID_PUBLIC_KEY", "")
		if public == "" {
			return nil, nil
		}
		if err := validVAPIDPublicKey(public); err != nil {
			return nil, []error{err}
		}
		return &VAPID{PublicKey: public}, nil
	}
	if get("VAPID_PUBLIC_KEY", "") == "" && get("VAPID_PRIVATE_KEY", "") == "" {
		return nil, nil
	}
	var missing []string
	for _, k := range vapidKeys {
		if get(k, "") == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return nil, []error{fmt.Errorf("VAPID configuration is partial; missing %s", strings.Join(missing, ", "))}
	}
	v := &VAPID{
		PublicKey:  get("VAPID_PUBLIC_KEY", ""),
		PrivateKey: get("VAPID_PRIVATE_KEY", ""),
		Subject:    get("VAPID_SUBJECT", ""),
	}
	var errs []error
	if err := v.Validate(); err != nil {
		errs = append(errs, err)
	}
	if !strings.HasPrefix(v.Subject, "mailto:") && !strings.HasPrefix(v.Subject, "https://") {
		errs = append(errs, errors.New("VAPID_SUBJECT must start with mailto: or https://"))
	}
	return v, errs
}

// Validate checks that both keys decode and that the public key belongs to the private key.
func (v *VAPID) Validate() error {
	if err := validVAPIDPublicKey(v.PublicKey); err != nil {
		return err
	}
	pub, _ := base64.RawURLEncoding.DecodeString(v.PublicKey)
	raw, err := base64.RawURLEncoding.DecodeString(v.PrivateKey)
	if err != nil || len(raw) != 32 {
		return errors.New("VAPID_PRIVATE_KEY must be an unpadded base64url 32-byte P-256 scalar")
	}
	priv, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return errors.New("VAPID_PRIVATE_KEY is not a valid P-256 scalar")
	}
	if !bytes.Equal(priv.PublicKey().Bytes(), pub) {
		return errors.New("VAPID_PUBLIC_KEY does not match VAPID_PRIVATE_KEY")
	}
	return nil
}

// validVAPIDPublicKey checks that key is an unpadded base64url uncompressed P-256 point on the curve.
func validVAPIDPublicKey(key string) error {
	pub, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return errors.New("VAPID_PUBLIC_KEY must be an unpadded base64url uncompressed P-256 point (65 bytes)")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("VAPID_PUBLIC_KEY is not a point on P-256")
	}
	return nil
}

// parseAdminIDs reads a comma-separated list of GitHub user ids. An empty value is allowed.
func parseAdminIDs(raw string) ([]int64, error) {
	var ids []int64
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("ADMIN_GITHUB_IDS must be a comma-separated list of positive GitHub user ids")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9-_.]+/[A-Za-z0-9-_.]+$`)

func validRepository(s string) error {
	if !repositoryPattern.MatchString(s) {
		return errors.New("RELEASE_REPOSITORY must look like owner/repository")
	}
	return nil
}
