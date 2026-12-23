package capability

import contract "jimu/internal/contract/metadata"

// 以下别名让生成器核心包只 import internal/capability，而不直接 import
// internal/contract；组合事实的类型仍由 contract 定义，避免出现第二份描述。
type (
	// Descriptor 是 contract.Descriptor 的别名。
	Descriptor = contract.Descriptor
	// MountPoint 是 contract.MountPoint 的别名。
	MountPoint = contract.MountPoint
	// BaseService 是 contract.BaseService 的别名。
	BaseService = contract.BaseService
	// ConfigSpec 是 contract.ConfigSpec 的别名。
	ConfigSpec = contract.ConfigSpec
	// ProtectedHTTPMiddlewareMode 是 contract.ProtectedHTTPMiddlewareMode 的别名。
	ProtectedHTTPMiddlewareMode = contract.ProtectedHTTPMiddlewareMode
)

const (
	// MountPublic 见 contract.MountPublic。
	MountPublic = contract.MountPublic
	// MountProtected 见 contract.MountProtected。
	MountProtected = contract.MountProtected
	// MountSelfManaged 见 contract.MountSelfManaged。
	MountSelfManaged = contract.MountSelfManaged
	// MountNone 见 contract.MountNone。
	MountNone = contract.MountNone

	// BaseServiceDatabase 见 contract.BaseServiceDatabase。
	BaseServiceDatabase = contract.BaseServiceDatabase
	// BaseServiceRedis 见 contract.BaseServiceRedis。
	BaseServiceRedis = contract.BaseServiceRedis
	// BaseServiceKafka 见 contract.BaseServiceKafka。
	BaseServiceKafka = contract.BaseServiceKafka
	// BaseServiceRabbitMQ 见 contract.BaseServiceRabbitMQ。
	BaseServiceRabbitMQ = contract.BaseServiceRabbitMQ
	// BaseServiceS3 见 contract.BaseServiceS3。
	BaseServiceS3 = contract.BaseServiceS3

	// ProtectedHTTPMiddlewareNone 见 contract.ProtectedHTTPMiddlewareNone。
	ProtectedHTTPMiddlewareNone = contract.ProtectedHTTPMiddlewareNone
	// ProtectedHTTPMiddlewarePrimary 见 contract.ProtectedHTTPMiddlewarePrimary。
	ProtectedHTTPMiddlewarePrimary = contract.ProtectedHTTPMiddlewarePrimary
	// ProtectedHTTPMiddlewareFallback 见 contract.ProtectedHTTPMiddlewareFallback。
	ProtectedHTTPMiddlewareFallback = contract.ProtectedHTTPMiddlewareFallback
)
