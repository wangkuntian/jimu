// Package contract declares metadata-only capability and composition types.
// It deliberately imports only the standard library and no HTTP/Gin runtime types.
package contract

import "io/fs"

// MountPoint 决定能力的 HTTP 路由挂载方式。
type MountPoint string

const (
	// MountPublic 挂在 /api/v1 上且不套用受保护中间件（登录、回调、验证码等公开端点）。
	MountPublic MountPoint = "public"
	// MountProtected 挂在 /api/v1 上并套用受保护中间件（认证 + 租户注入 + 限流）。
	MountProtected MountPoint = "protected"
	// MountSelfManaged 由能力自行决定挂载与中间件（如 auth 内部同时有公开与受保护子组）。
	MountSelfManaged MountPoint = "self-managed"
	// MountNone 无 HTTP 路由、不参与受保护中间件（路由缺失的能力不得实现 RegisterHTTP）。
	MountNone MountPoint = "none"
)

// ProtectedHTTPMiddlewareMode 声明能力如何参与受保护路由的中间件链。
type ProtectedHTTPMiddlewareMode string

const (
	ProtectedHTTPMiddlewareNone     ProtectedHTTPMiddlewareMode = ""
	ProtectedHTTPMiddlewarePrimary  ProtectedHTTPMiddlewareMode = "primary"
	ProtectedHTTPMiddlewareFallback ProtectedHTTPMiddlewareMode = "fallback"
)

// BaseService 是能力在运行期依赖的内核基础服务。
type BaseService string

const (
	BaseServiceDatabase BaseService = "db"
	BaseServiceRedis    BaseService = "redis"
	BaseServiceKafka    BaseService = "kafka"
	BaseServiceRabbitMQ BaseService = "rabbitmq"
	BaseServiceS3       BaseService = "s3"
)

// Permission 能力声明的权限点。
type Permission struct {
	Name     string
	Resource string
	Action   string
}

// ConfigSpec 声明能力拥有的一个配置段。
type ConfigSpec struct {
	Section string
	New     func() any
}

// Descriptor 能力对外的静态描述。
type Descriptor struct {
	Name                    string
	Requires                []string
	Mount                   MountPoint
	SoftRequires            []string
	Drivers                 []string
	Conflicts               []string
	Provides                []ProvidedPort
	Consumes                []ConsumedPort
	DriverSpecs             []DriverSpec
	Permissions             []Permission
	Owns                    []string
	Migrations              fs.FS
	MigrationSchemaDeps     []string
	BaseServices            []BaseService
	ProtectedHTTPMiddleware ProtectedHTTPMiddlewareMode
	Configs                 []ConfigSpec
	Assets                  []string
}

// Normalized 返回归一化后的挂载点。
func (d Descriptor) Normalized() MountPoint {
	switch d.Mount {
	case MountPublic, MountSelfManaged, MountNone:
		return d.Mount
	default:
		return MountProtected
	}
}

// Describable 由能力实现以声明自身描述。
type Describable interface {
	Descriptor() Descriptor
}

// Validity 描述能力组合的结构合法性。
type Validity string

const (
	ValidityValid   Validity = "valid"
	ValidityInvalid Validity = "invalid"
)

// SupportLevel 描述能力组合获得的官方支持程度。
type SupportLevel string

const (
	SupportCertified    SupportLevel = "certified"
	SupportValidated    SupportLevel = "validated"
	SupportExperimental SupportLevel = "experimental"
)

// ProvidedPort 声明能力在装配期注册的 contract 端口。
type ProvidedPort struct {
	Name string
}

// ConsumedPort 声明能力从装配上下文读取的 contract 端口。
type ConsumedPort struct {
	Name     string
	Required bool
}

// DriverSpec 为一个已声明的驱动补充组合元数据。
type DriverSpec struct {
	Name         string
	BaseServices []BaseService
}

// ProvisioningPermission 是系统角色权限的纯数据描述。
type ProvisioningPermission struct{ Resource, Action string }

type RoleScope string

const (
	RoleScopePlatform RoleScope = "platform"
	RoleScopeTenant   RoleScope = "tenant"
)

const (
	RoleCodePlatformSuperAdmin = "platform_super_admin"
	RoleCodePlatformAuditor    = "platform_auditor"
	RoleCodeTenantAdmin        = "tenant_admin"
	RoleCodeTenantMember       = "tenant_member"
)

// SystemRoleSpec 是 seed 与租户开通共享的系统角色定义。
type SystemRoleSpec struct {
	Code           string
	Name           string
	Description    string
	Scope          RoleScope
	AllPermissions bool
	Permissions    []ProvisioningPermission
}

// PlatformSystemRoles 返回平台级系统角色。
func PlatformSystemRoles() []SystemRoleSpec {
	return []SystemRoleSpec{
		{
			Code:           RoleCodePlatformSuperAdmin,
			Name:           "平台超级管理员",
			Description:    "拥有平台全部权限",
			Scope:          RoleScopePlatform,
			AllPermissions: true,
		},
		{
			Code:        RoleCodePlatformAuditor,
			Name:        "平台审计员",
			Description: "只读查看平台租户、用户、角色、权限与审计日志",
			Scope:       RoleScopePlatform,
			Permissions: []ProvisioningPermission{
				{Resource: "/api/v1/tenants", Action: "GET"},
				{Resource: "/api/v1/users", Action: "GET"},
				{Resource: "/api/v1/users/*", Action: "GET"},
				{Resource: "/api/v1/roles", Action: "GET"},
				{Resource: "/api/v1/roles/*", Action: "GET"},
				{Resource: "/api/v1/roles/*/permissions", Action: "GET"},
				{Resource: "/api/v1/permissions", Action: "GET"},
				{Resource: "/api/v1/audits", Action: "GET"},
				{Resource: "/api/v1/audits/*", Action: "GET"},
				{Resource: "/api/v1/audits/export", Action: "GET"},
			},
		},
	}
}

// TenantSystemRoles 返回租户级系统角色。
func TenantSystemRoles() []SystemRoleSpec {
	return []SystemRoleSpec{
		{
			Code:        RoleCodeTenantAdmin,
			Name:        "租户管理员",
			Description: "管理当前租户用户并分配租户内角色",
			Scope:       RoleScopeTenant,
			Permissions: []ProvisioningPermission{
				{Resource: "/api/v1/users", Action: "GET"},
				{Resource: "/api/v1/users", Action: "POST"},
				{Resource: "/api/v1/users/*", Action: "GET"},
				{Resource: "/api/v1/users/*", Action: "PUT"},
				{Resource: "/api/v1/users/*", Action: "DELETE"},
				{Resource: "/api/v1/users/*/roles", Action: "POST"},
				{Resource: "/api/v1/roles/options", Action: "GET"},
				{Resource: "/api/v1/audits", Action: "GET"},
				{Resource: "/api/v1/audits/*", Action: "GET"},
			},
		},
		{
			Code:        RoleCodeTenantMember,
			Name:        "租户成员",
			Description: "当前租户的普通成员",
			Scope:       RoleScopeTenant,
		},
	}
}

// IsPlatformOnlyPermission 判断权限是否只属于平台级。
func IsPlatformOnlyPermission(resource, _ string) bool {
	switch {
	case resource == "/api/v1/tenants", stringsHasPrefix(resource, "/api/v1/tenants/"):
		return true
	case resource == "/api/v1/tenant-plans", stringsHasPrefix(resource, "/api/v1/tenant-plans/"):
		return true
	case resource == "/api/v1/permissions", stringsHasPrefix(resource, "/api/v1/permissions/"):
		return true
	case resource == "/api/v1/roles":
		return true
	case stringsHasPrefix(resource, "/api/v1/roles/") && resource != "/api/v1/roles/options":
		return true
	case resource == "/api/v1/admin", stringsHasPrefix(resource, "/api/v1/admin/"):
		return true
	default:
		return false
	}
}

func stringsHasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
