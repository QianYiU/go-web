package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

// Only logout may use an expired, correctly signed token to revoke its session.
func (s *Service) verify(raw string, logout bool) (db.AuthRefreshOwnerRow, bool) {
	var owner db.AuthRefreshOwnerRow
	if len(s.jwt.Secret) < 32 {
		return owner, false
	}
	options := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"}), jwt.WithStrictDecoding(), jwt.WithExpirationRequired()}
	if logout {
		options = append(options, jwt.WithoutClaimsValidation())
	}
	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return []byte(s.jwt.Secret), nil
	}, options...)
	if err != nil || !token.Valid || claims["type"] != "access" {
		return owner, false
	}
	if logout {
		exp, expErr := claims.GetExpirationTime()
		nbf, nbfErr := claims.GetNotBefore()
		if expErr != nil || exp == nil || nbfErr != nil || (nbf != nil && time.Now().Before(nbf.Time)) {
			return owner, false
		}
	}
	sub, _ := claims["sub"].(string)
	sid, _ := claims["sid"].(string)
	jti, _ := claims["jti"].(string)
	uid, err := httpx.ParseID(sub)
	if err != nil || sub[0] == '0' || len(sid) != 36 || len(jti) != 36 || uuid.Validate(jti) != nil || uuid.Validate(sid) != nil || owner.SessionID.Scan(sid) != nil {
		return owner, false
	}
	owner.UserID = uid
	return owner, true
}

func (s *Service) digest(raw string) string {
	mac := hmac.New(sha256.New, []byte(s.jwt.RefreshSecret))
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) issue(ctx context.Context, q *db.Queries, owner db.AuthRefreshOwnerRow, mode string, expires pgtype.Timestamp, persistent bool) (credentials, error) {
	if len(s.jwt.Secret) < 32 || len(s.jwt.RefreshSecret) < 32 {
		return credentials{}, &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Authentication unavailable"}
	}
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": strconv.FormatInt(owner.UserID, 10), "sid": owner.SessionID.String(), "jti": uuid.NewString(),
		"type": "access", "iat": now.Unix(), "exp": now.Add(s.jwt.ExpiresIn).Unix(),
	})
	access, err := token.SignedString([]byte(s.jwt.Secret))
	if err != nil {
		return credentials{}, err
	}
	var random [32]byte
	rand.Read(random[:])
	refresh := base64.RawURLEncoding.EncodeToString(random[:])
	id, err := s.ids.NextID()
	if err != nil {
		return credentials{}, err
	}
	err = q.AuthCreateRefresh(ctx, db.AuthCreateRefreshParams{
		ID: id, UserID: owner.UserID, SessionID: owner.SessionID, TokenHash: s.digest(refresh),
		ExpirationMode: mode, ExpiresAt: expires, IsPersistent: persistent,
	})
	if err != nil {
		return credentials{}, err
	}
	return credentials{AccessToken: access, refresh: refresh, expires: expires.Time, persistent: persistent}, nil
}
