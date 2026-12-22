# Views / Metrics

## 核心职责

业务交付与效能指标看板，提供多维度图表、趋势分析和筛选能力。

## 关键文件与入口

- `MetricsPage.tsx` — 指标看板主页。
- `metricsBusinessDelivery.ts` / `metricsExecutive.ts` — 业务交付/高管指标数据模型。
- `metricsChartOptions.ts` — 图表 ECharts 配置。
- `metricsRates.ts` — 速率指标计算。
- `metricsSpaceFilter.ts` — 空间筛选。

## 典型业务调用链

```textnsrc/views/metrics/MetricsPage  → metricsBusinessDelivery / metricsExecutive  → src/api/metricsApi.ts  → backend
```
