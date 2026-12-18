package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/identity"
)

const refreshCookie = "refreshToken"

func invalid(c *gin.Context, field, message string) {
	httpx.Error(c, &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed",
		Errors: []httpx.FieldError{{Field: field, Message: message}}})
}

// Match case-sensitive DTO field names, distinguishing null from an omitted
// optional field. Login and registration strip unknown keys.
func bindFields(c *gin.Context, strict bool, fields map[string]any) bool {
	var body map[string]json.RawMessage
	if !httpx.BindJSON(c, &body, false) {
		return false
	}
	for key, raw := range body {
		dst, known := fields[key]
		if !known {
			if strict {
				invalid(c, key, "Unknown field")
				return false
			}
			continue
		}
		if string(raw) == "null" || json.Unmarshal(raw, dst) != nil {
			invalid(c, key, "Invalid field value")
			return false
		}
	}
	return true
}

func (s *Service) register(c *gin.Context) {
	var input account.Registration
	if !bindFields(c, false, map[string]any{"email": &input.Email, "username": &input.Username, "password": &input.Password}) {
		return
	}
	ctx := c.Request.Context()
	profile, err := s.accounts.Register(ctx, input)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	id, err := httpx.ParseID(profile.ID)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	result, err := s.accounts.WithAccess(ctx, id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusCreated, result)
}

func (s *Service) handleLogin(c *gin.Context) {
	input := loginInput{RememberMe: true}
	var username *string
	if !bindFields(c, false, map[string]any{"email": &input.Email, "username": &username, "password": &input.Password, "rememberMe": &input.RememberMe}) {
		return
	}
	if input.Email != "" {
		email, ok := identity.NormalizeEmail(input.Email)
		if !ok {
			invalid(c, "email", "Invalid email format")
			return
		}
		input.Email = email
	}
	if username != nil {
		if !identity.ValidUsername(*username) {
			invalid(c, "username", "Invalid username")
			return
		}
		input.Username = *username
	}
	if input.Username == "" && input.Email == "" {
		invalid(c, "username", "email or username is required")
		return
	}
	if input.Password == "" {
		invalid(c, "password", "Password is required")
		return
	}
	result, err := s.login(c.Request.Context(), input, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.writeCookie(c, result)
	httpx.Success(c, http.StatusOK, result)
}

func (s *Service) handleRefresh(c *gin.Context) {
	raw := readCookie(c.Request)
	if raw == "" {
		s.writeCookie(c, credentials{})
		httpx.Fail(c, unauthorized("Missing refresh token"))
		return
	}
	result, err := s.refresh(c.Request.Context(), raw)
	if err != nil {
		s.writeCookie(c, credentials{})
		httpx.Fail(c, err)
		return
	}
	s.writeCookie(c, result)
	httpx.Success(c, http.StatusOK, result)
}

func (s *Service) handleLogout(c *gin.Context) {
	s.writeCookie(c, credentials{})
	bearer, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		bearer = ""
	}
	if err := s.logout(c.Request.Context(), readCookie(c.Request), bearer); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, nil)
}

func readCookie(r *http.Request) string {
	cookie, err := r.Cookie(refreshCookie)
	if err != nil {
		return ""
	}
	token, err := url.PathUnescape(cookie.Value)
	if err != nil {
		return ""
	}
	return token
}

func (s *Service) writeCookie(c *gin.Context, result credentials) {
	cookie := &http.Cookie{Name: refreshCookie, Value: result.refresh, Path: s.cookiePath, Secure: s.secure, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if result.refresh == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0).UTC()
	} else if result.persistent {
		cookie.Expires = result.expires
	}
	http.SetCookie(c.Writer, cookie)
}

func (s *Service) getProfile(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	include := query["includeAccess"]
	if err != nil || len(include) > 1 || len(include) == 1 && include[0] != "true" && include[0] != "false" {
		invalid(c, "includeAccess", "Expected true or false")
		return
	}
	actor, _ := api.CurrentActor(c)
	var profile any
	if len(include) == 1 && include[0] == "true" {
		profile, err = s.accounts.WithAccess(c.Request.Context(), actor.ID)
	} else {
		profile, err = s.accounts.Profile(c.Request.Context(), actor.ID)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, profile)
}

func (s *Service) updateProfile(c *gin.Context) {
	var input account.UpdateProfileInput
	if !httpx.BindJSON(c, &input, true) {
		return
	}
	actor, _ := api.CurrentActor(c)
	result, err := s.accounts.UpdateProfile(c.Request.Context(), actor, input)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, result)
}

func (s *Service) changePassword(c *gin.Context) {
	var old, next string
	if !bindFields(c, true, map[string]any{"oldPassword": &old, "password": &next}) {
		return
	}
	if old == "" {
		invalid(c, "oldPassword", "Password is required")
		return
	}
	actor, _ := api.CurrentActor(c)
	if err := s.accounts.ChangePassword(c.Request.Context(), actor, old, next); err != nil {
		httpx.Fail(c, err)
		return
	}
	s.writeCookie(c, credentials{})
	httpx.Success(c, http.StatusOK, nil)
}
