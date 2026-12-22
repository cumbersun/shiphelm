package logic

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本轮锚点必须随审计落库，否则 Lark worker 回捞不到"这一轮写了什么"，
// 回复里就附不上对象链接——而且是静默的：写入照常成功，只是链接没了。
//
// 靠人逐个记得在 AgentAuditMeta 里带上 TurnID 不现实：构造点有二十多处，散在各个
// 写 logic 里，将来每新增一个写工具就多一处。这条守卫按 AST 检查：**凡是能拿到
// req.MCPContext 的构造点（说明这一处有锚点可传），就必须把 TurnID 传进去**。
//
// 用 AST 而不是文本匹配，是因为这些字面量大多跨行，且注释里也会出现 MCPContext 字样。
func TestAgentAuditMetaAlwaysCarriesTurnIDWhenAvailable(t *testing.T) {
	files, err := filepath.Glob("agent_mcp_*_logic.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("一个 agent_mcp_*_logic.go 都没扫到，多半是工作目录不对")
	}

	var missing []string
	checked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, nil, 0) // 不带 ParseComments：注释不参与判断
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			ident, ok := lit.Type.(*ast.Ident)
			if !ok || ident.Name != "AgentAuditMeta" {
				return true
			}
			// 这一处能不能拿到锚点：看它是否已经在引用 req.MCPContext 的别的字段。
			usesMCPContext := false
			hasTurnID := false
			for _, element := range lit.Elts {
				kv, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "TurnID" {
					hasTurnID = true
				}
				ast.Inspect(kv.Value, func(inner ast.Node) bool {
					sel, ok := inner.(*ast.SelectorExpr)
					if ok && sel.Sel.Name == "MCPContext" {
						usesMCPContext = true
					}
					return true
				})
			}
			if usesMCPContext {
				checked++
				if !hasTurnID {
					missing = append(missing,
						file+":"+fset.Position(lit.Pos()).String())
				}
			}
			return true
		})
	}

	if checked == 0 {
		t.Fatal("一个带 req.MCPContext 的 AgentAuditMeta 都没扫到——守卫本身失效了，先修扫描")
	}
	if len(missing) > 0 {
		t.Fatalf("下列 AgentAuditMeta 能拿到 req.MCPContext 却没传 TurnID，"+
			"这一轮的写操作回捞不到、Abee 回复里会缺链接（且不报错）：\n  %s",
			strings.Join(missing, "\n  "))
	}
	t.Logf("已检查 %d 个带 MCPContext 的 AgentAuditMeta 构造点，全部带上了 TurnID", checked)
}

// 顺带钉住审计落库这一环：meta 里有 TurnID，但如果 insertAgentActionAudit 不把它
// 写进 auditContext，回捞照样查不到。
func TestAuditContextPersistsTurnID(t *testing.T) {
	source, err := os.ReadFile("agent_mcp_audit_logic.go")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "agent_mcp_audit_logic.go", source, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	found := false
	ast.Inspect(parsed, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if ok && lit.Kind == token.STRING && lit.Value == `"turnId"` {
			found = true
		}
		return true
	})
	if !found {
		t.Fatal(`insertAgentActionAudit 没有把 turnId 写进 auditContext，回捞会查不到本轮的写操作`)
	}
}
