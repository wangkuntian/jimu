package frameworkmanifest

import (
	"fmt"
	contract "jimu/internal/contract/metadata"
	"sort"
	"strings"
)

// ServiceSelection is the resolved base-service view of a request.
//
// Explicit holds the canonical specs the user asked for (--services plus the
// --db alias), Base is the effective abstract base-service union (explicit ∪
// capability BaseServices ∪ driver BaseServices) and DBDialect is the
// effective database dialect (explicit db variant, else mysql).
type ServiceSelection struct {
	Explicit  []string
	Base      map[contract.BaseService]bool
	DBDialect string
}

type serviceSpec struct {
	Canonical      string
	Base           contract.BaseService
	Dialect        string
	ConfigSections []string
}

var serviceSpecTable = []serviceSpec{
	{Canonical: "db:mysql", Base: contract.BaseServiceDatabase, Dialect: "mysql", ConfigSections: []string{"db", "id"}},
	{Canonical: "db:postgres", Base: contract.BaseServiceDatabase, Dialect: "postgres", ConfigSections: []string{"db", "id"}},
	{Canonical: "redis", Base: contract.BaseServiceRedis, ConfigSections: []string{"redis", "ratelimit"}},
	{Canonical: "kafka", Base: contract.BaseServiceKafka, ConfigSections: []string{"kafka"}},
	{Canonical: "rabbitmq", Base: contract.BaseServiceRabbitMQ, ConfigSections: []string{"rabbitmq"}},
	{Canonical: "s3", Base: contract.BaseServiceS3, ConfigSections: []string{"s3"}},
}

const validServiceSpecs = "db, db:mysql, db:postgres, redis, kafka, rabbitmq, s3"

func canonicalServiceSpec(item string) (string, bool) {
	if item == "db" {
		return "db:mysql", true
	}
	for _, spec := range serviceSpecTable {
		if spec.Canonical == item {
			return spec.Canonical, true
		}
	}
	return "", false
}

func serviceSpecFor(spec string) (serviceSpec, bool) {
	for _, entry := range serviceSpecTable {
		if entry.Canonical == spec {
			return entry, true
		}
	}
	return serviceSpec{}, false
}

func baseServiceForSpec(spec string) (contract.BaseService, bool) {
	entry, ok := serviceSpecFor(spec)
	if !ok {
		return "", false
	}
	return entry.Base, true
}

// ParseServices parses --services and the deprecated --db alias into sorted,
// unique canonical specs. Bare "db" normalizes to "db:mysql"; --db=x is an
// explicit db:x selection and conflicts with an explicit db spec in --services.
func ParseServices(raw, dbAlias string) ([]string, error) {
	seen := map[string]bool{}
	explicitDB := ""
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		for _, token := range strings.Split(trimmed, ",") {
			item := strings.ToLower(strings.TrimSpace(token))
			if item == "" {
				return nil, fmt.Errorf("--services contains an empty service spec (valid: %s)", validServiceSpecs)
			}
			canonical, ok := canonicalServiceSpec(item)
			if !ok {
				return nil, fmt.Errorf("unknown service %q (valid: %s)", item, validServiceSpecs)
			}
			if strings.HasPrefix(canonical, "db:") {
				if explicitDB != "" && explicitDB != canonical {
					return nil, fmt.Errorf("conflicting db specs in --services: %s and %s", explicitDB, canonical)
				}
				explicitDB = canonical
			}
			seen[canonical] = true
		}
	}
	if strings.TrimSpace(dbAlias) != "" {
		if explicitDB != "" {
			return nil, fmt.Errorf("--db conflicts with explicit db service %q in --services: use either --db or --services=%s", explicitDB, explicitDB)
		}
		dialect, err := normalizeDBDriver(dbAlias)
		if err != nil {
			return nil, err
		}
		seen["db:"+dialect] = true
	}
	explicit := make([]string, 0, len(seen))
	for spec := range seen {
		explicit = append(explicit, spec)
	}
	sort.Strings(explicit)
	return explicit, nil
}

// DialectForServices returns the effective db dialect for explicit service
// specs: db:postgres selects the postgresql dialect, everything else defaults to mysql.
func DialectForServices(services []string) string {
	return dialectFromSpecs(services)
}

func dialectFromSpecs(specs []string) string {
	for _, spec := range specs {
		if entry, ok := serviceSpecFor(spec); ok && entry.Dialect != "" {
			return entry.Dialect
		}
	}
	return "mysql"
}

// requestDBAlias merges the DB and DBDriver fields (NewOptions keeps DB as an
// alias for --db). Empty means no explicit alias selection.
func requestDBAlias(req Request) (string, error) {
	alias := ""
	for _, raw := range []string{req.DBDriver, req.DB} {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		normalized, err := normalizeDBDriver(raw)
		if err != nil {
			return "", err
		}
		if alias != "" && alias != normalized {
			return "", fmt.Errorf("conflicting database selections: %s and %s", alias, normalized)
		}
		alias = normalized
	}
	return alias, nil
}

// resolveServices resolves explicit services against the request and the
// already-resolved capability selection.
func resolveServices(sel selection, req Request) (ServiceSelection, error) {
	alias, err := requestDBAlias(req)
	if err != nil {
		return ServiceSelection{}, err
	}
	explicit, err := ParseServices(req.Services, alias)
	if err != nil {
		return ServiceSelection{}, err
	}
	base := map[contract.BaseService]bool{}
	for _, spec := range explicit {
		if service, ok := baseServiceForSpec(spec); ok {
			base[service] = true
		}
	}
	all, _ := allDescriptors()
	selectedNames := make(map[string]bool, len(sel.declared))
	for _, name := range sel.declared {
		selectedNames[name] = true
	}
	for _, descriptor := range all {
		if !selectedNames[descriptor.Name] {
			continue
		}
		for _, service := range descriptorBaseServices(descriptor, sel.drivers[descriptor.Name]) {
			base[service] = true
		}
	}
	return ServiceSelection{
		Explicit:  explicit,
		Base:      base,
		DBDialect: dialectFromSpecs(explicit),
	}, nil
}

// effectiveBaseServices returns the effective abstract base service set:
// explicit services ∪ capability BaseServices ∪ driver BaseServices.
func effectiveBaseServices(sel selection) map[contract.BaseService]bool {
	out := map[contract.BaseService]bool{}
	for _, spec := range sel.services {
		if service, ok := baseServiceForSpec(spec); ok {
			out[service] = true
		}
	}
	for service, enabled := range sel.baseServices {
		if enabled {
			out[service] = true
		}
	}
	all, _ := allDescriptors()
	selectedNames := baseServiceCapabilityNames(sel)
	for _, descriptor := range all {
		if !selectedNames[descriptor.Name] {
			continue
		}
		for _, service := range descriptorBaseServices(descriptor, sel.drivers[descriptor.Name]) {
			out[service] = true
		}
	}
	return out
}

func baseServiceCapabilityNames(sel selection) map[string]bool {
	names := make(map[string]bool, len(sel.declared)+len(sel.migration))
	for _, name := range sel.declared {
		names[name] = true
	}
	for _, name := range sel.migration {
		names[name] = true
	}
	return names
}
