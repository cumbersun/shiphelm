package logic

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// 中和函数本身有单测，但单测绿 ≠ 它被接进了上传流程。这个守卫盯的是"接线"：
// 两个物料上传入口都必须真的调用它，必须限定在 requirement-attachment，
// 且必须排在 MIME 一致性校验之后（顺序反了会拿改写过的字节去判 MIME）。
//
// 为什么按源码而不是跑真实上传：真实路径要 StorageClient / StorageObjectsModel /
// ProjectRepo 一整套 svcCtx，构造成本远大于收益；真实行为由 test 环境 e2e 验（AC-3.1）。
//
// 为什么用 AST 而不是逐行文本匹配：第一版用的是"跳过以 // 开头的行"，反证时发现
// 把调用改成**行内**注释（`_ = x // body, ... = neutralize...(body)`）它照样数得到，
// 守卫被自己的过滤规则骗过去。AST 里注释根本不是语句，这类洞天然不存在。

const materialUploadSource = "project_material_api_logic.go"

// 两个入口：UploadProjectMaterial（/api/projects/:id/materials）
// 与 uploadProjectMaterialStandaloneWithStatus（/api/projects/materials，渗透报告用的那个）。
var materialUploadFuncs = []string{
	"UploadProjectMaterial",
	"uploadProjectMaterialStandaloneWithStatus",
}

// collectCallOrder 返回该函数体内按出现顺序排列的目标调用名（只认真实调用表达式）。
func collectCallOrder(t *testing.T, funcName string, wanted map[string]bool) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, materialUploadSource, nil, 0) // 不带 ParseComments：注释不进 AST
	if err != nil {
		t.Fatalf("parse %s: %v", materialUploadSource, err)
	}
	var target *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == funcName {
			target = fn
			break
		}
	}
	if target == nil {
		t.Fatalf("函数 %s 不存在于 %s——被改名或删除了，接线守卫必须同步更新", funcName, materialUploadSource)
	}
	var order []string
	ast.Inspect(target, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && wanted[ident.Name] {
			order = append(order, ident.Name)
		}
		return true
	})
	return order
}

func TestCSVFormulaNeutralizeIsWiredIntoBothUploadPaths(t *testing.T) {
	wanted := map[string]bool{
		"validateMaterialMimeConsistency":         true,
		"neutralizeCSVFormulaInjection":           true,
		"isRequirementAttachmentMaterialCategory": true,
	}
	for _, funcName := range materialUploadFuncs {
		t.Run(funcName, func(t *testing.T) {
			order := collectCallOrder(t, funcName, wanted)

			idxValidate, idxNeutralize, idxScope := -1, -1, -1
			for i, name := range order {
				switch name {
				case "validateMaterialMimeConsistency":
					if idxValidate < 0 {
						idxValidate = i
					}
				case "neutralizeCSVFormulaInjection":
					idxNeutralize = i
				case "isRequirementAttachmentMaterialCategory":
					idxScope = i
				}
			}

			if idxNeutralize < 0 {
				t.Fatalf("%s 没有调用 neutralizeCSVFormulaInjection：CSV 公式注入防护未接线", funcName)
			}
			if idxScope < 0 {
				t.Fatalf("%s 没有用 isRequirementAttachmentMaterialCategory 限定范围："+
					"中和会对所有 category 生效，与既定口径不符", funcName)
			}
			if idxValidate < 0 {
				t.Fatalf("%s 没有调用 validateMaterialMimeConsistency", funcName)
			}
			if idxNeutralize < idxValidate {
				t.Fatalf("%s 里中和排在 MIME 一致性校验之前："+
					"校验必须看用户上传的原始字节，顺序反了会拿改写过的内容判 MIME", funcName)
			}
		})
	}
}
