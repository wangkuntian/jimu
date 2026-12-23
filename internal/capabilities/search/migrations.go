package search

import (
	"embed"

	"jimu/internal/contract"
)

// migrationsFS 能力自带迁移（Task 3：能力迁移经 embed 进二进制）。
//
//go:embed migrations
var migrationsFS embed.FS

// Descriptor 能力静态描述：无 HTTP 路由（MountNone），拥有 search_documents 表。
var Descriptor = contract.Descriptor{
	Name:         "search",
	Mount:        contract.MountNone,
	Migrations:   migrationsFS,
	Owns:         []string{"search_documents"},
	Drivers:      []string{"mysql", "postgres"},
	DriverSpecs:  []contract.DriverSpec{{Name: "mysql"}, {Name: "postgres"}},
	BaseServices: []contract.BaseService{contract.BaseServiceDatabase},
}
