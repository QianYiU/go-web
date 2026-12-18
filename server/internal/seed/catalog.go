package seed

import (
	_ "embed"
	"encoding/json"
)

//go:embed catalog.json
var catalogJSON []byte

var initialCatalog = loadCatalog()

func loadCatalog() catalog {
	var data catalog
	if err := json.Unmarshal(catalogJSON, &data); err != nil {
		panic("invalid seed catalog")
	}
	return data
}

type catalog struct {
	Departments  []department
	Positions    []position
	Roles        []role
	Permissions  []permission
	Menus        []menu
	Grants       []grant
	Dictionaries []dictionary
	Configs      []systemConfig
	Notices      []notice
}

type entry struct {
	Name        string
	Code        string
	Order       int32
	Description string `json:"desc"`
}

type department struct {
	entry
	Parent string
	Leader string
	Phone  string
	Email  string
	Demo   bool
}

type position struct {
	entry
	Demo bool
}

type role struct {
	entry
	SystemKey string
}

type permission struct {
	entry
	Type int32
}

type menu struct {
	entry
	Type      int32
	Parent    string
	Path      string
	Icon      string
	Component string
	Auth      string
	Hidden    bool
	KeepAlive bool
}

type grant struct {
	Role        string
	Permissions []string
	Menus       []string
}

type dictionary struct {
	entry
	Items []struct {
		Label   string
		Value   string
		Order   int32
		TagType string
	}
}

type systemConfig struct {
	Name            string
	Key             string
	Value           string
	ProductionValue *string
	Type            string
	Description     string `json:"desc"`
}

type notice struct {
	Title     string
	Content   string
	Type      int32
	CreatedBy string
}
