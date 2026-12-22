import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';

// Protect the real page entrypoints against Hooks skipped by loading returns.
for (const name of ['BoardPageV5']) {
    test(`${name} invokes Hooks before any conditional return`, () => {
        const source = ts.createSourceFile(`${name}.tsx`, readFileSync(new URL(`./${name}.tsx`, import.meta.url), 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
        const component = source.statements.find((node): node is ts.FunctionDeclaration => ts.isFunctionDeclaration(node) && node.name?.text === name);
        assert.ok(component?.body);
        let canHaveReturned = false;
        function scan(node: ts.Node, predicate: (node: ts.Node) => boolean): boolean {
            if (ts.isFunctionLike(node)) return false;
            if (predicate(node)) return true;
            return ts.forEachChild(node, child => scan(child, predicate) || undefined) === true;
        }
        for (const statement of component.body.statements) {
            const containsHook = scan(statement, node => ts.isCallExpression(node)
                && (ts.isIdentifier(node.expression) ? /^use[A-Z]/.test(node.expression.text)
                    : ts.isPropertyAccessExpression(node.expression) && /^use[A-Z]/.test(node.expression.name.text)));
            assert.ok(!canHaveReturned || !containsHook, `${name}:${source.getLineAndCharacterOfPosition(statement.getStart()).line + 1}: Hook after conditional return`);
            canHaveReturned ||= scan(statement, ts.isReturnStatement);
        }
    });
}
