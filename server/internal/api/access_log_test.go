package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/shared/httpx"
)

func TestRouterAccessLogByEnvironment(t *testing.T) {
	type submission struct {
		Title    string `json:"title"`
		Password string `json:"password"`
	}
	type profile struct {
		Name        string `json:"name"`
		Email       string `json:"email"`
		AccessToken string `json:"accessToken"`
	}
	type row struct {
		submission
		ID      string  `json:"id"`
		Profile profile `json:"profile"`
	}
	wantRow := row{
		submission: submission{Title: "sample-title", Password: "sample-password"},
		ID:         "9007199254740993",
		Profile:    profile{Name: "sample-name", Email: "sample@example.test", AccessToken: "sample-access-token"},
	}
	const keyword = "sample-keyword"

	for _, environment := range []string{"development", "production", "test"} {
		t.Run(environment, func(t *testing.T) {
			var logs bytes.Buffer
			cfg := config.Config{Environment: environment, HTTP: config.HTTP{APIPrefix: "api"}}
			deps := Dependencies{
				CheckDatabase: func(context.Context) error { return nil },
				Logger:        slog.New(slog.NewJSONHandler(&logs, nil)),
				Limiter:       new(testLimiter),
			}
			router, err := NewRouter(cfg, deps, func(r *Routes) {
				r.Handle(http.MethodPost, "/sample", Policy{Public: true}, func(c *gin.Context) {
					result := row{ID: wantRow.ID, Profile: wantRow.Profile}
					if httpx.BindJSON(c, &result.submission, true) {
						httpx.Success(c, http.StatusOK, httpx.NewPage(httpx.PageRequest{}, 11, []row{result}))
					}
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/sample?keyword="+keyword+"&accessToken=sample-query-token",
				strings.NewReader(`{"title":"sample-title","password":"sample-password"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			var reply struct {
				Success bool
				Data    httpx.Page[row]
			}
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != http.StatusOK || !reply.Success ||
				reply.Data.Total != 11 || len(reply.Data.List) != 1 || reply.Data.List[0] != wantRow {
				t.Fatalf("unexpected client response (%d): %s", w.Code, w.Body)
			}

			var entry struct {
				Request struct {
					Query map[string]any
					Body  submission
				}
				Response struct {
					Data struct {
						List  []row
						Count int
						Total int
					}
				}
			}
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("invalid access log: %v: %s", err, &logs)
			}
			for _, sensitive := range []string{wantRow.Password, wantRow.Profile.Email, wantRow.Profile.AccessToken, "sample-query-token"} {
				if strings.Contains(logs.String(), sensitive) {
					t.Fatalf("sensitive value %q in access log: %s", sensitive, &logs)
				}
			}
			data := entry.Response.Data
			if environment == "development" {
				if entry.Request.Query["keyword"] != keyword || entry.Request.Body.Title != wantRow.Title ||
					len(data.List) != 1 || data.List[0].ID != wantRow.ID || data.List[0].Profile.Name != wantRow.Profile.Name {
					t.Fatalf("missing access log details: %s", &logs)
				}
				return
			}
			if entry.Request.Query["keyword"] != "[redacted]" || entry.Request.Body.Title != "[redacted]" ||
				data.List != nil || data.Count != 1 || data.Total != 11 {
				t.Fatalf("unexpected access log summary: %s", &logs)
			}
			for _, detail := range []string{keyword, wantRow.Title, wantRow.Profile.Name, wantRow.ID} {
				if strings.Contains(logs.String(), detail) {
					t.Fatalf("unexpected detail %q in access log: %s", detail, &logs)
				}
			}
		})
	}
}
