package incident

// EvidenceExtension describes a planned incident bridge. It carries no credentials,
// deployment state or invocation endpoint. Only persisted evidence is scoreable.
type EvidenceExtension struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Purpose  string `json:"purpose"`
	State    string `json:"state"`
}

func reservedExtensions() []EvidenceExtension {
	return []EvidenceExtension{
		{"database", "数据库", "MySQL / PostgreSQL", "连接等待、慢查询指纹", "reserved"},
		{"queue", "消息队列", "Kafka / RabbitMQ", "消费延迟、堆积与阻塞", "reserved"},
		{"cache", "缓存与协调服务", "Redis / ZooKeeper", "热点、延迟、会话与选举", "reserved"},
		{"trace", "调用链", "Tempo / OpenTelemetry", "脱敏调用链、上下游耗时", "reserved"},
		{"topology", "业务拓扑", "CMDB / 拓扑 MCP", "资产归属、调用依赖", "reserved"},
		{"runtime", "Java 运行时", "Arthas 证据桥接", "匹配会话的线程与 JVM 快照", "reserved"},
		{"change", "变更与巡检", "Jenkins / Helm / Holmes Operator", "发布批次与健康检查结果", "reserved"},
	}
}
