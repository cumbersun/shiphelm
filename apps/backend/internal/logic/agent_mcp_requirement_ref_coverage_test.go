package logic

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// 口径守卫：凡是从 Agent 入参取到需求引用的地方，都必须先过一次 resolveAgentRequirementRef，
// 否则那串 REQ-XXXX / 纯数字会一路打到 Postgres 的 uuid 列上，变成 500 并回显原始输入。
//
// 这条守卫被绕过三次，每次都是同一个教训——检查粒度比缺陷粒度粗：
//  1. 最初只认 req./normalized. 两种写法，写工具用的是 arguments.，整批漏掉；
//  2. 扩展到 arguments. 后仍是**文件级**判断，于是 agent_mcp_bug_logic.go 因为
//     SearchBugs 用过解析就整体算通过，同文件里的 CreateBug 漏了没人发现，
//     直到真实建单时炸出 AUDIT_WRITE_FAILED。
//
// 所以这版改成**函数级**：解析 AST，逐个函数体检查，谁用谁负责。
func TestEveryAgentEntryResolvesRequirementRef(t *testing.T) {
	// 只查 AgentMCPLogic 上的**导出方法**——那才是 handler 直接调用的入口。
	// 内部辅助函数（小写）与纯 decode/normalize 函数的入参都来自已解析的调用方，
	// 在那一层重复解析既多余、也会把纯函数拖去碰数据库。
	//
	// ResolveEntities 例外：它本身就是解析器（entity.resolve），
	// requirement_id 在那里是可选的检索范围，由内部按实体类型各自处理。
	exempt := map[string]string{
		"ResolveEntities": "entity.resolve 自身就是解析器",
	}

	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var offenders []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "agent_mcp_") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, skip := exempt[fn.Name.Name]; skip {
				continue
			}
			if !fn.Name.IsExported() || !isAgentMCPLogicMethod(fn) {
				continue
			}
			var usesRef, resolves bool
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.SelectorExpr:
					// 只认 req/normalized/arguments 上的 RequirementID —— 那才是 Agent 入参。
					if node.Sel.Name == "RequirementID" {
						if ident, ok := node.X.(*ast.Ident); ok {
							switch ident.Name {
							case "req", "normalized", "arguments":
								usesRef = true
							}
						}
					}
				case *ast.Ident:
					if node.Name == "resolveAgentRequirementRef" {
						resolves = true
					}
				}
				return true
			})
			if usesRef && !resolves {
				offenders = append(offenders, name+":"+fn.Name.Name)
			}
		}
	}
	if len(offenders) > 0 {
		t.Fatalf("这些函数从 Agent 入参取了 RequirementID 却没解析引用，"+
			"传 REQ-XXXX / 纯数字会打到 uuid 列上变成 500：\n  %s",
			strings.Join(offenders, "\n  "))
	}
}

// 同一条口径，扩到工作项与产物（REQ-3774 子需求 A）。
//
// 需求引用那条守卫被绕过三次的教训在这里同样成立，而且这次多一个更隐蔽的坑：
// 写信封入口会拿 path 上的引用去比 arguments 里的引用、再把它写进审计行的
// resource_id。少解析一步，"path 给 uuid、arguments 给 WI-123"这种完全合理的组合
// 会被判成两者不一致，或者把 WI-123 当稳定 ID 写进审计——那一列以后再也关联不回对象。
//
// 所以判据只有一条：入口收了工作项 / 产物引用，就必须调对应的解析器。
func TestEveryAgentEntryResolvesWorkItemAndArtifactRef(t *testing.T) {
	// 豁免只在"这个入口拿到的引用已经在别处解析过"时成立，
	// 不是"这条暂时先不做"的存放处。入口下线了，条目也要跟着删——
	// 下面那条"豁免名单里的 X 已经不是……"就是防这个。
	// 眼下一条都不需要：所有收对象引用的入口都自己解析。
	exempt := map[string]string{}
	// 参数名或入参字段名长这样，就说明这个入口在收对象引用。
	paramNames := map[string]bool{
		"workItemID": true, "workItemRef": true, "artifactID": true, "artifactRef": true,
	}
	fieldNames := map[string]bool{"WorkItemID": true, "ArtifactID": true}
	resolvers := map[string]bool{
		"resolveAgentWorkItemRef": true, "resolveAgentArtifactRef": true, "resolveAgentNumberedRef": true,
	}

	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var offenders []string
	seenExempt := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "agent_mcp_") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || !fn.Name.IsExported() || !isAgentMCPLogicMethod(fn) {
				continue
			}
			usesRef := false
			if fn.Type.Params != nil {
				for _, field := range fn.Type.Params.List {
					for _, ident := range field.Names {
						if paramNames[ident.Name] {
							usesRef = true
						}
					}
				}
			}
			resolves := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.SelectorExpr:
					if fieldNames[node.Sel.Name] {
						if ident, ok := node.X.(*ast.Ident); ok {
							switch ident.Name {
							case "req", "normalized", "arguments":
								usesRef = true
							}
						}
					}
				case *ast.Ident:
					if resolvers[node.Name] {
						resolves = true
					}
				}
				return true
			})
			if !usesRef {
				continue
			}
			if _, skip := exempt[fn.Name.Name]; skip {
				seenExempt[fn.Name.Name] = true
				continue
			}
			if !resolves {
				offenders = append(offenders, name+":"+fn.Name.Name)
			}
		}
	}
	if len(offenders) > 0 {
		t.Errorf("这些 Agent 入口收了工作项 / 产物引用却没解析，"+
			"模型传 WI-123 / ART-123 会被当成 uuid 打到库上变成 500：\n  %s\n"+
			"修法二选一：调 resolveAgentWorkItemRef / resolveAgentArtifactRef；"+
			"或者确认它拿到的引用已在别处解析过，把它连同理由加进本测试的 exempt。",
			strings.Join(offenders, "\n  "))
	}
	for name := range exempt {
		if !seenExempt[name] {
			t.Errorf("豁免名单里的 %s 已经不是收对象引用的 Agent 入口了，请把这条删掉", name)
		}
	}
}

// isAgentMCPLogicMethod 判断是不是 AgentMCPLogic 上的方法（handler 调的就是这些）。
func isAgentMCPLogicMethod(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	ident, ok := star.X.(*ast.Ident)
	return ok && ident.Name == "AgentMCPLogic"
}
