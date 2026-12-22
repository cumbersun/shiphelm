const phaseLabels: Record<string, string> = {
    test: '测试', prod: '生产', staging: '预发', regress: '回归', smoke: '冒烟', canary: '灰度', self: '自查',
};

export function bugDiscoveryPhaseLabel(phase?: string): string {
    return phase ? phaseLabels[phase] ?? phase : '未设置';
}
