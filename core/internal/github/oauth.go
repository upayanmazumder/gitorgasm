package github

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// AuthorizeURL builds the web application flow URL with state and a PKCE S256 challenge.
func (c *Client) AuthorizeURL(state, codeChallenge string) string {
	q := url.Values{}
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.OAuthCallback)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("allow_signup", "false")
	return c.cfg.WebBaseURL + "/login/oauth/authorize?" + q.Encode()
}

// InstallURL is where users install the App on an organization.
func (c *Client) InstallURL() string { return c.cfg.InstallURL }

// ExchangeCode calls POST https://github.com/login/oauth/access_token for a user token.
func (c *Client) ExchangeCode(ctx context.Context, code, codeVerifier string) (*models.UserToken, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.OAuthCallback)
	form.Set("code_verifier", codeVerifier)
	return c.oauthToken(ctx, form)
}

// RefreshUserToken calls POST /login/oauth/access_token with grant_type=refresh_token.
// GitHub documents this OAuth endpoint outside the REST operationId catalog.
func (c *Client) RefreshUserToken(ctx context.Context, refreshToken string) (*models.UserToken, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	return c.oauthToken(ctx, form)
}

func (c *Client) oauthToken(ctx context.Context, form url.Values) (*models.UserToken, error) {
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebBaseURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		models.UserToken
		Error string `json:"error"`
	}
	if _, err := c.do(ctx, "oauth/access-token", "oauth", req, &out); err != nil {
		return nil, err
	}
	// GitHub reports OAuth failures with HTTP 200 and an error field.
	if out.Error != "" {
		return nil, oauthError(http.StatusOK, out.Error)
	}
	if form.Get("grant_type") != "refresh_token" && out.AccessToken == "" {
		return nil, &APIError{Operation: "oauth/access-token", Status: http.StatusOK, Kind: KindTransient, Message: "incomplete oauth response"}
	}
	if out.ExpiresIn > 0 && out.ExpiresIn <= int64((1<<63-1)/time.Second) {
		out.ExpiresAt = c.now().Add(time.Duration(out.ExpiresIn) * time.Second)
	}
	if out.RefreshTokenExpiresIn > 0 && out.RefreshTokenExpiresIn <= int64((1<<63-1)/time.Second) {
		out.RefreshExpiresAt = c.now().Add(time.Duration(out.RefreshTokenExpiresIn) * time.Second)
	}
	return &out.UserToken, nil
}

func oauthError(status int, code string) *APIError {
	kind := KindTransient
	switch code {
	case "bad_refresh_token":
		kind = KindUnauthorized
	case "incorrect_client_credentials", "unsupported_grant_type", "redirect_uri_mismatch",
		"bad_verification_code", "unverified_user_email":
		kind = KindInvalid
	case "slow_down":
		kind = KindRateLimited
	default:
		code = "oauth_error"
	}
	return &APIError{Operation: "oauth/access-token", Status: status, Kind: kind, OAuthCode: code, Message: code, RetryAfter: time.Minute}
}
