package knowledgeaccess

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 零业务库约束：知识访问包不得导入数据库驱动、持有 DSN 或凭据。
// 源许可与精确引用只经应用端口在线校验，不建本地副本或缓存。
var forbiddenImports = []string{
	"database/sql", "pgx", "internal/infrastructure",
}

var forbiddenCode = []string{
	"sql.Open", "sql.DB", "sql.Tx", "KNOWLEDGE_DATABASE_DSN",
	"postgres://", "CREATE TABLE", "TRUNCATE", "INSERT INTO",
}

// TestZeroBusinessDatabase 逐文件静态断言导入块与生产代码，不依赖运行时装配。
func TestZeroBusinessDatabase(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("无法枚举知识访问包源文件: %v", err)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		t.Run(path+"/导入块", func(t *testing.T) {
			for _, token := range forbiddenImports {
				if strings.Contains(importBlock(body), token) {
					t.Fatalf("%s 导入了业务库或基础设施: %s", path, token)
				}
			}
		})
		// 生产代码额外禁止 DSN、连接类型与任何 SQL 写语句；断言文件自身只留词表。
		if path == "nodb_test.go" {
			continue
		}
		t.Run(path+"/生产代码", func(t *testing.T) {
			for _, token := range forbiddenCode {
				if strings.Contains(body, token) {
					t.Fatalf("%s 出现业务库或凭据用法: %s", path, token)
				}
			}
		})
	}
}

// importBlock 只取 Go 的导入声明区，避免把正文注释或错误用例当作真实依赖。
func importBlock(s string) string {
	start := strings.Index(s, "import (")
	if start < 0 {
		return ""
	}
	rest := s[start:]
	end := strings.Index(rest, "\n)")
	if end < 0 {
		return rest
	}
	return rest[:end]
}
