import { Loader2 } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { type LoginInput, loginSchema } from "#/contracts/account";
import { GLOBAL_CONFIG } from "@/global-config";
import { useSignIn } from "@/hooks/use-sign-in";
import { Button } from "@/ui/button";
import { Checkbox } from "@/ui/checkbox";
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/ui/form";
import { Input } from "@/ui/input";
import { cn } from "@/utils";
import { sharedZodResolver } from "@/utils/shared-zod-resolver";
import { LoginStateEnum, useLoginStateContext } from "./providers/login-provider";

export function LoginForm({ className, ...props }: React.ComponentPropsWithoutRef<"form">) {
	const { t } = useTranslation();
	const [loading, setLoading] = useState(false);

	const { loginState, setLoginState } = useLoginStateContext();
	const reloadPage = GLOBAL_CONFIG.routerMode === "backend";
	const signIn = useSignIn({ reloadPage });

	const form = useForm<LoginInput>({
		resolver: sharedZodResolver<LoginInput>(loginSchema),
		defaultValues: {
			username: "super_admin",
			password: "SuperAdmin123!",
			rememberMe: true,
		},
	});

	if (loginState !== LoginStateEnum.LOGIN) return null;

	const handleFinish = async (values: LoginInput) => {
		setLoading(true);
		try {
			await signIn(values);
			toast.success(t("sys.login.loginSuccessTitle"), { closeButton: true });
			if (reloadPage) {
				window.location.href = GLOBAL_CONFIG.publicPath + GLOBAL_CONFIG.defaultRoute.replace(/^\//, "");
			}
		} catch {
			// Sign-in errors are shown by the auth request or mutation.
		} finally {
			setLoading(false);
		}
	};

	return (
		<div className={cn("flex flex-col gap-6", className)}>
			<Form {...form} {...props}>
				<form onSubmit={form.handleSubmit(handleFinish)} className="space-y-4">
					<div className="flex flex-col items-center gap-2 text-center">
						<h1 className="text-2xl font-bold">{t("sys.login.signInFormTitle")}</h1>
						<p className="text-balance text-sm text-muted-foreground">{t("sys.login.signInFormDescription")}</p>
					</div>

					<FormField
						control={form.control}
						name="username"
						render={({ field }) => (
							<FormItem>
								<FormLabel>{t("sys.login.userName")}</FormLabel>
								<FormControl>
									<Input placeholder="super_admin" {...field} />
								</FormControl>
								<FormMessage />
							</FormItem>
						)}
					/>

					<FormField
						control={form.control}
						name="password"
						render={({ field }) => (
							<FormItem>
								<FormLabel>{t("sys.login.password")}</FormLabel>
								<FormControl>
									<Input type="password" placeholder="SuperAdmin123!" {...field} suppressHydrationWarning />
								</FormControl>
								<FormMessage />
							</FormItem>
						)}
					/>

					<div className="flex flex-row justify-between">
						<FormField
							control={form.control}
							name="rememberMe"
							render={({ field }) => (
								<div className="flex items-center space-x-2">
									<Checkbox
										id="remember"
										checked={field.value}
										onCheckedChange={(checked) => field.onChange(checked === true)}
									/>
									<label
										htmlFor="remember"
										className="text-sm font-medium leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70"
									>
										{t("sys.login.rememberMe")}
									</label>
								</div>
							)}
						/>
						<Button type="button" variant="link" onClick={() => setLoginState(LoginStateEnum.RESET_PASSWORD)} size="sm">
							{t("sys.login.forgetPassword")}
						</Button>
					</div>

					<Button type="submit" className="w-full" disabled={loading}>
						{loading && <Loader2 className="animate-spin mr-2" />}
						{t("sys.login.loginButton")}
					</Button>
				</form>
			</Form>
		</div>
	);
}

export default LoginForm;
