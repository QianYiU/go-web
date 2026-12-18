import { useTranslation } from "react-i18next";
import type { ScheduledTaskRunResponse } from "#/contracts/scheduled-task";
import { Badge } from "@/ui/badge";
import { Drawer, DrawerContent, DrawerDescription, DrawerHeader, DrawerTitle } from "@/ui/drawer";

type RunDetailDrawerProps = {
	run: ScheduledTaskRunResponse | null;
	open: boolean;
	onOpenChange: (open: boolean) => void;
};

const badgeVariant = {
	QUEUED: "warning",
	RUNNING: "info",
	SUCCESS: "success",
	FAILED: "error",
	SKIPPED: "default",
} as const;

function JsonBlock({ value }: { value: unknown }) {
	return (
		<pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-lg border bg-muted/45 p-3 font-mono text-xs leading-5">
			{JSON.stringify(value, null, 2)}
		</pre>
	);
}

export function RunDetailDrawer({ run, open, onOpenChange }: RunDetailDrawerProps) {
	const { t } = useTranslation();
	return (
		<Drawer open={open} onOpenChange={onOpenChange} direction="right">
			<DrawerContent className="w-full overflow-y-auto sm:max-w-xl">
				<DrawerHeader className="border-b px-6 py-5">
					<DrawerTitle>{t("scheduledTask.runDetail.title")}</DrawerTitle>
					<DrawerDescription>{run?.taskName ?? "-"}</DrawerDescription>
				</DrawerHeader>
				{run ? (
					<div className="space-y-6 p-6">
						<div className="grid grid-cols-2 gap-x-6 gap-y-4 text-sm">
							<div>
								<div className="text-muted-foreground">{t("scheduledTask.fields.status")}</div>
								<Badge className="mt-1" variant={badgeVariant[run.status]}>
									{t(`scheduledTask.runStatus.${run.status}`)}
								</Badge>
							</div>
							<div>
								<div className="text-muted-foreground">{t("scheduledTask.fields.trigger")}</div>
								<div className="mt-1 font-medium">{t(`scheduledTask.trigger.${run.triggerType}`)}</div>
							</div>
							<div>
								<div className="text-muted-foreground">{t("scheduledTask.fields.startedAt")}</div>
								<div className="mt-1">{run.startedAt ? new Date(run.startedAt).toLocaleString() : "-"}</div>
							</div>
							<div>
								<div className="text-muted-foreground">{t("scheduledTask.fields.duration")}</div>
								<div className="mt-1 font-mono">{run.durationMs == null ? "-" : `${run.durationMs} ms`}</div>
							</div>
							<div className="col-span-2">
								<div className="text-muted-foreground">Job ID</div>
								<div className="mt-1 break-all font-mono text-xs">{run.bullJobId ?? "-"}</div>
							</div>
						</div>

						<section>
							<h3 className="mb-2 text-sm font-semibold">{t("scheduledTask.fields.parameters")}</h3>
							<JsonBlock value={run.parameters} />
						</section>

						{run.output !== null ? (
							<section>
								<h3 className="mb-2 text-sm font-semibold">{t("scheduledTask.fields.output")}</h3>
								<JsonBlock value={run.output} />
							</section>
						) : null}

						{run.errorMessage || run.skipReason ? (
							<section>
								<h3 className="mb-2 text-sm font-semibold text-error">{t("scheduledTask.fields.error")}</h3>
								<div className="rounded-lg border border-error/25 bg-error/5 p-3 text-sm text-error">
									{run.errorMessage ?? run.skipReason}
								</div>
								{run.errorStack ? (
									<pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap rounded-lg bg-muted p-3 font-mono text-xs">
										{run.errorStack}
									</pre>
								) : null}
							</section>
						) : null}
					</div>
				) : null}
			</DrawerContent>
		</Drawer>
	);
}
