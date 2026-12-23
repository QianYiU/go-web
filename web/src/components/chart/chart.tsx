import ReactApexChart, { type Props as ApexChartProps } from "react-apexcharts";
import { chartWrapper } from "./styles.css";

// Vite can expose the CommonJS wrapper around react-apexcharts' default export.
const ApexChart = (ReactApexChart as { default?: typeof ReactApexChart }).default ?? ReactApexChart;

export function Chart(props: ApexChartProps) {
	return (
		<div className={chartWrapper}>
			<ApexChart
				{...props}
				options={{
					...props.options,
					chart: {
						...props.options?.chart,
						// 优化响应式性能
						animations: {
							...props.options?.chart?.animations,
							enabled: true,
							speed: 200, // 减少动画时间
							animateGradually: {
								enabled: false, // 禁用渐进动画
							},
							dynamicAnimation: {
								enabled: true,
								speed: 200, // 减少动态动画时间
							},
						},
						// 启用硬件加速
						redrawOnParentResize: true,
						redrawOnWindowResize: true,
					},
				}}
			/>
		</div>
	);
}
