package security

import (
	"errors"
	"slices"
	"testing"

	"go-web/server/internal/shared/httpx"
)

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("want %d, got %v", code, err)
	}
}

func TestManagementScope(t *testing.T) {
	a := PolicyActor{Actor: Actor{ID: 1, Permissions: []string{"user:update", "user:delete", "user:reset-password", "role:update", "role:delete", "role:assign-access"}}, PermissionIDs: []int64{1, 2}, MenuIDs: []int64{3}}
	if !a.CanGrant(nil, nil) || !a.CanGrant([]int64{2}, []int64{3}) || a.CanGrant([]int64{3}, nil) || a.CanGrant(nil, []int64{1}) {
		t.Fatal("delegation must check both ID sets")
	}
	wantStatus(t, a.RequireSuperAdmin(), 403)
	for _, tc := range []struct {
		kind   Kind
		id     int64
		target scope
		want   []string
	}{
		{User, 1, scope{}, []string{"update", "delete"}},
		{User, 2, scope{permissionIDs: []int64{1}}, []string{"update", "delete", "resetPassword"}},
		{User, 3, scope{protected: true}, []string{}},
		{Role, 4, scope{permissionIDs: []int64{1, 5}}, []string{}},
		{Role, 5, scope{system: true}, []string{"update", "assignAccess"}},
		{Role, 6, scope{}, []string{"update", "delete", "assignAccess"}},
	} {
		got := a.actions(tc.kind, tc.id, tc.target)
		if got == nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s/%d actions %v, want %v", tc.kind, tc.id, got, tc.want)
		}
	}
	a.IsSuperAdmin = true
	if !a.canManage(scope{protected: true}) || a.RequireSuperAdmin() != nil {
		t.Fatal("system admin scope")
	}
	wantStatus(t, a.Require("disabled:permission"), 403)
}
