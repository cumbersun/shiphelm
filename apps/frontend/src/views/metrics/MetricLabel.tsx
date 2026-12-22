import { FormulaHint } from './FormulaHint';
import { METRIC_EXPLANATIONS } from './metricExplanations';

export function MetricLabel({ label, metric = label }: { label: string; metric?: string }) {
    const formula = METRIC_EXPLANATIONS[metric];
    return <span className="inline-flex items-center gap-1">{label}{formula && <FormulaHint formula={formula} label={`${label}计算逻辑`} />}</span>;
}
