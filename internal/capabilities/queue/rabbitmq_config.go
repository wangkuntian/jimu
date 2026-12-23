// internal/capabilities/queue/rabbitmq_config.go
package queue

// RabbitMQConfig RabbitMQ 队列配置。连接信息归内核 config.RabbitMQConfig（顶层 rabbitmq.url）。
type RabbitMQConfig struct {
	QueueName string `mapstructure:"queue"`    // 队列名（YAML 键沿用 queue）
	Exchange  string `mapstructure:"exchange"` // 交换机名
}
