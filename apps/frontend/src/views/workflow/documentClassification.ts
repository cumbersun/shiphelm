/** Missing flags preserve legacy context retrieval; ordinary document nodes are flat. */
export function classifiesDocuments(node: { stepGate?: { classifyDocuments?: boolean }; outputs?: { name: string; presentation?: string }[] }) {
    return node.stepGate?.classifyDocuments ?? Boolean(node.outputs?.some(output => output.presentation === 'CONTEXT_LIST' || ['业务规则', '历史需求', '产品文档'].includes(output.name)));
}
