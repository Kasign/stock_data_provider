// Package bootstrap exposes Notification-owned startup contracts to the Root Server.
package bootstrap

import (
	"example.com/stock-analysis-flow/internal/notification/storage"
)

// SchemaStatements 返回模块当前完整数据库结构，供 Root Server 启动时初始化。
func SchemaStatements() []string {
	return storage.SchemaStatements()
}
