package organization

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
)

type repositoryCursor struct {
	Name           string `json:"n"`
	ID             int64  `json:"i"`
	InstallationID int64  `json:"s"`
	Query          string `json:"q"`
}

func (s *Handler) Repositories(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are malformed")
		return
	}
	for key, values := range q {
		if (key != "q" && key != "limit" && key != "cursor") || len(values) != 1 {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are unknown or repeated")
			return
		}
	}
	search := q.Get("q")
	if !utf8.ValidString(search) || strings.ContainsFunc(search, unicode.IsControl) {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "q must be valid UTF-8 without control characters")
		return
	}
	search = strings.ToLower(strings.TrimSpace(search))
	if utf8.RuneCountInString(search) > 100 {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "q must contain at most 100 characters")
		return
	}
	limit := defaultPageSize
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > maxPageSize {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var after *tenancy.RepoCursor
	if q.Has("cursor") {
		c, err := decodeCursor(q.Get("cursor"), instID, search)
		if err != nil {
			response.Error(w, r, http.StatusBadRequest, "invalid_cursor", "cursor does not match this repository request")
			return
		}
		after = &tenancy.RepoCursor{Name: c.Name, ID: c.ID}
	}
	var repos []tenancy.Repository
	err = store.WithInstallation(r.Context(), s.Pool, u.UserID, instID, func(tx pgx.Tx) error {
		var err error
		repos, err = tenancy.UserListRepositories(r.Context(), tx, u.UserID, instID, search, after, limit+1)
		return err
	})
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	resp := listResponse[tenancy.Repository]{Data: repos}
	if len(repos) > limit {
		resp.Data = repos[:limit]
		last := resp.Data[limit-1]
		next := encodeCursor(repositoryCursor{Name: strings.ToLower(last.Name), ID: last.GitHubID, InstallationID: instID, Query: search})
		resp.NextCursor = &next
	}
	response.JSON(w, http.StatusOK, resp)
}

func encodeCursor(c repositoryCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(v string, installationID int64, search string) (*repositoryCursor, error) {
	if len(v) > 2048 {
		return nil, errors.New("invalid cursor")
	}
	b, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	var c repositoryCursor
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if !utf8.Valid(b) || decoder.Decode(&c) != nil || c.ID <= 0 || c.Name == "" ||
		c.InstallationID != installationID || c.Query != search {
		return nil, errors.New("invalid cursor")
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid cursor")
	}
	return &c, nil
}
