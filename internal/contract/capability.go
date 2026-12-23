package contract

import (
	metadata "jimu/internal/contract/metadata"
)

// Metadata-only types live in internal/contract/metadata so CLI/generator code can
// import them without pulling Gin or runtime capability implementations.
type (
	MountPoint                  = metadata.MountPoint
	ProtectedHTTPMiddlewareMode = metadata.ProtectedHTTPMiddlewareMode
	BaseService                 = metadata.BaseService
	Permission                  = metadata.Permission
	ConfigSpec                  = metadata.ConfigSpec
	Descriptor                  = metadata.Descriptor
	Validity                    = metadata.Validity
	SupportLevel                = metadata.SupportLevel
	ProvidedPort                = metadata.ProvidedPort
	ConsumedPort                = metadata.ConsumedPort
	DriverSpec                  = metadata.DriverSpec
	Describable                 = metadata.Describable
	ProvisioningPermission      = metadata.ProvisioningPermission
	RoleScope                   = metadata.RoleScope
	SystemRoleSpec              = metadata.SystemRoleSpec
)

const (
	MountPublic      = metadata.MountPublic
	MountProtected   = metadata.MountProtected
	MountSelfManaged = metadata.MountSelfManaged
	MountNone        = metadata.MountNone

	ProtectedHTTPMiddlewareNone     = metadata.ProtectedHTTPMiddlewareNone
	ProtectedHTTPMiddlewarePrimary  = metadata.ProtectedHTTPMiddlewarePrimary
	ProtectedHTTPMiddlewareFallback = metadata.ProtectedHTTPMiddlewareFallback

	BaseServiceDatabase = metadata.BaseServiceDatabase
	BaseServiceRedis    = metadata.BaseServiceRedis
	BaseServiceKafka    = metadata.BaseServiceKafka
	BaseServiceRabbitMQ = metadata.BaseServiceRabbitMQ
	BaseServiceS3       = metadata.BaseServiceS3

	ValidityValid   = metadata.ValidityValid
	ValidityInvalid = metadata.ValidityInvalid

	SupportCertified    = metadata.SupportCertified
	SupportValidated    = metadata.SupportValidated
	SupportExperimental = metadata.SupportExperimental

	RoleScopePlatform = metadata.RoleScopePlatform
	RoleScopeTenant   = metadata.RoleScopeTenant

	RoleCodePlatformSuperAdmin = metadata.RoleCodePlatformSuperAdmin
	RoleCodePlatformAuditor    = metadata.RoleCodePlatformAuditor
	RoleCodeTenantAdmin        = metadata.RoleCodeTenantAdmin
	RoleCodeTenantMember       = metadata.RoleCodeTenantMember
)

// PlatformSystemRoles 保留既有 contract 入口。
func PlatformSystemRoles() []SystemRoleSpec { return metadata.PlatformSystemRoles() }

// TenantSystemRoles 保留既有 contract 入口。
func TenantSystemRoles() []SystemRoleSpec { return metadata.TenantSystemRoles() }

// IsPlatformOnlyPermission 保留既有 contract 入口。
func IsPlatformOnlyPermission(resource, action string) bool {
	return metadata.IsPlatformOnlyPermission(resource, action)
}

// Describe 读取能力描述；未实现 Describable 或传入 nil 时回退为零值描述。
func Describe(m Module) Descriptor {
	if m == nil {
		return Descriptor{}
	}
	if d, ok := m.(Describable); ok {
		return d.Descriptor()
	}
	return Descriptor{Name: m.Name()}
}
