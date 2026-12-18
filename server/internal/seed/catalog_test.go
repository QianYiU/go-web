package seed

import (
	"encoding/csv"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCatalogCoversRouteAndMenuPermissions(t *testing.T) {
	permissions := make(map[string]bool)
	for _, permission := range initialCatalog.Permissions {
		if permission.Code == "" || permissions[permission.Code] {
			t.Fatalf("invalid or duplicate permission code %q", permission.Code)
		}
		permissions[permission.Code] = true
	}
	file, err := os.Open("../../test/contract/routes.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	routes, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes[1:] {
		access := route[3]
		if strings.Contains(access, ":") && !permissions[access] {
			t.Errorf("missing permission %q for %s %s", access, route[1], route[2])
		}
	}

	menus := make(map[string]menu)
	for _, menu := range initialCatalog.Menus {
		if _, exists := menus[menu.Code]; menu.Code == "" || exists {
			t.Fatalf("invalid or duplicate menu code %q", menu.Code)
		}
		if _, exists := menus[menu.Parent]; menu.Parent != "" && !exists {
			t.Errorf("menu %q must follow parent %q in seed order", menu.Code, menu.Parent)
		}
		if menu.Auth != "" && !permissions[menu.Auth] {
			t.Errorf("menu %q references unknown permission %q", menu.Code, menu.Auth)
		}
		menus[menu.Code] = menu
	}
	roles := make(map[string]bool)
	for _, role := range initialCatalog.Roles {
		roles[role.Code] = true
	}
	grantsByRole := make(map[string]grant)
	for _, grant := range initialCatalog.Grants {
		if !roles[grant.Role] {
			t.Errorf("grants reference unknown role %q", grant.Role)
		}
		if _, exists := grantsByRole[grant.Role]; exists {
			t.Errorf("duplicate grants for role %q", grant.Role)
		}
		grantsByRole[grant.Role] = grant
		assertCodes(t, grant.Role, grant.Permissions, permissions)
		for _, code := range grant.Menus {
			menu, exists := menus[code]
			if !exists {
				t.Errorf("role %q references unknown menu %q", grant.Role, code)
				continue
			}
			if menu.Parent != "" && !slices.Contains(grant.Menus, menu.Parent) {
				t.Errorf("role %q cannot reach parent of menu %q", grant.Role, code)
			}
			if menu.Auth != "" && !slices.Contains(grant.Permissions, menu.Auth) {
				t.Errorf("role %q lacks permission %q for menu %q", grant.Role, menu.Auth, code)
			}
		}
	}
	if len(grantsByRole) != len(roles) {
		t.Error("each initial role must have a grant set")
	}
	super := grantsByRole["super_admin"]
	if len(super.Permissions) != len(permissions) || len(super.Menus) != len(menus) {
		t.Error("super administrator must have every baseline permission and menu")
	}
	for _, role := range []string{"admin", "user", "editor", "auditor"} {
		if slices.Contains(grantsByRole[role].Permissions, "login-log:delete") || slices.Contains(grantsByRole[role].Permissions, "operation-log:delete") {
			t.Errorf("role %q must start without log cleanup permissions", role)
		}
	}
}

func assertCodes(t *testing.T, owner string, codes []string, valid map[string]bool) {
	t.Helper()
	seen := make(map[string]bool)
	for _, code := range codes {
		if !valid[code] || seen[code] {
			t.Errorf("%s has invalid or duplicate permission %q", owner, code)
		}
		seen[code] = true
	}
}
