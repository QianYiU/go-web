import { isAxiosError } from "axios";
import { Loader2 } from "lucide-react";
import { type PropsWithChildren, useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
	type RequestPasswordResetCodeInput,
	type ResetPasswordByEmailInput,
	requestPasswordResetCodeSchema,
	resetPasswordByEmailSchema,
} from "#/contracts/account";
import userService from "@/api/services/userService";
import { PasswordRequirements } from "@/components/auth/password-requirements";
import { Icon } from "@/components/icon";
import { Button } from "@/ui/button";
import { Form, FormControl, FormField, FormItem, FormLabel, useFormField } from "@/ui/form";
import { Input } from "@/ui/input";
import { sharedZodResolver } from "@/utils/shared-zod-resolver";
import { ReturnButton } from "./components/ReturnButton";
import { LoginStateEnum, useLoginStateContext } from "./providers/login-provider";

const RESEND_DELAY_SECONDS = 60;

const passwordFormSchema = resetPasswordByEmailSchema
	.pick({ verificationCode: true, password: true })
	.extend({ confirmPassword: resetPasswordByEmailSchema.shape.password })
	.refine(({ password, confirmPassword }) => password === confirmPassword, { path: ["confirmPassword"] });

type PasswordFormValues = Omit<ResetPasswordByEmailInput, "email"> & { confirmPassword: string };
type ResetError = "sendFailed" | "invalidOrExpiredCode" | "tryLater" | "resetFailed";

function requestErrorStatus(error: unknown) {
	return isAxiosError(error) ? error.response?.status : undefined;
}

function ResetFieldError({ children }: PropsWithChildren) {
	const { error, formMessageId } = useFormField();

	return error ? (
		<p className="text-sm text-destructive" id={formMessageId} role="alert">
			{children}
		</p>
	) : null;
}

function ResetPasswordFlow({ backToLogin }: { backToLogin: () => void }) {
	const { t } = useTranslation();
	const [email, setEmail] = useState("");
	const [sending, setSending] = useState(false);
	const [requestError, setRequestError] = useState<ResetError>();
	const [resendAt, setResendAt] = useState(0);
	const [resendSeconds, setResendSeconds] = useState(0);

	const emailForm = useForm<RequestPasswordResetCodeInput>({
		resolver: sharedZodResolver<RequestPasswordResetCodeInput>(requestPasswordResetCodeSchema),
		defaultValues: { email: "" },
	});
	const passwordForm = useForm<PasswordFormValues>({
		resolver: sharedZodResolver<PasswordFormValues>(passwordFormSchema),
		defaultValues: { verificationCode: "", password: "", confirmPassword: "" },
	});
	const { setFocus: focusPasswordForm } = passwordForm;
	const resetting = passwordForm.formState.isSubmitting;

	useEffect(() => {
		if (email) focusPasswordForm("verificationCode");
	}, [email, focusPasswordForm]);

	useEffect(() => {
		if (!resendAt) return;

		const timer = window.setInterval(() => {
			const remaining = Math.max(0, Math.ceil((resendAt - Date.now()) / 1000));
			setResendSeconds(remaining);
			if (remaining === 0) window.clearInterval(timer);
		}, 1000);

		return () => window.clearInterval(timer);
	}, [resendAt]);

	async function sendCode(values: RequestPasswordResetCodeInput) {
		setRequestError(undefined);
		setSending(true);
		try {
			await userService.requestPasswordResetCode(values);
			setEmail(values.email);
			setResendSeconds(RESEND_DELAY_SECONDS);
			setResendAt(Date.now() + RESEND_DELAY_SECONDS * 1000);
			passwordForm.resetField("verificationCode");
		} catch (error) {
			setRequestError(requestErrorStatus(error) === 429 ? "tryLater" : "sendFailed");
		} finally {
			setSending(false);
		}
	}

	async function resetPassword({ verificationCode, password }: PasswordFormValues) {
		setRequestError(undefined);
		try {
			await userService.resetPasswordByEmail({ email, verificationCode, password });
			toast.success(t("sys.login.passwordReset.success"));
			backToLogin();
		} catch (error) {
			const status = requestErrorStatus(error);
			if (status === 400) {
				setRequestError("invalidOrExpiredCode");
				focusPasswordForm("verificationCode");
			} else {
				setRequestError(status === 429 ? "tryLater" : "resetFailed");
			}
		}
	}

	function changeEmail() {
		setEmail("");
		setRequestError(undefined);
		setResendAt(0);
		passwordForm.reset();
	}

	const requestErrorMessage = requestError && (
		<p role="alert" className="text-sm text-destructive">
			{t(`sys.login.passwordReset.${requestError}`)}
		</p>
	);

	return (
		<>
			<div className="mb-8 text-center">
				<Icon icon="local:ic-reset-password" size="100" className="text-primary!" />
			</div>

			<div className="mb-4 flex flex-col items-center gap-2 text-center">
				<h1 className="text-2xl font-bold">{t("sys.login.forgetFormTitle")}</h1>
				<p className="wrap-anywhere text-sm text-muted-foreground">
					{email ? t("sys.login.passwordReset.delivery", { email }) : t("sys.login.passwordReset.emailPrompt")}
				</p>
			</div>

			{!email ? (
				<Form {...emailForm}>
					<form noValidate onSubmit={emailForm.handleSubmit(sendCode)} className="space-y-4">
						<FormField
							control={emailForm.control}
							name="email"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("sys.login.email")}</FormLabel>
									<FormControl>
										<Input type="email" autoComplete="email" readOnly={sending} {...field} />
									</FormControl>
									<ResetFieldError>{t("sys.login.passwordReset.emailInvalid")}</ResetFieldError>
								</FormItem>
							)}
						/>
						{requestErrorMessage}
						<Button type="submit" className="w-full" disabled={sending}>
							{sending && <Loader2 className="animate-spin" />}
							{t("sys.login.passwordReset.sendCode")}
						</Button>
					</form>
				</Form>
			) : (
				<Form {...passwordForm}>
					<form noValidate onSubmit={passwordForm.handleSubmit(resetPassword)} className="space-y-4">
						<div className="flex flex-wrap justify-between gap-2">
							<Button
								type="button"
								size="sm"
								variant="link"
								className="px-0"
								onClick={changeEmail}
								disabled={sending || resetting}
							>
								{t("sys.login.passwordReset.changeEmail")}
							</Button>
							<Button
								type="button"
								size="sm"
								variant="link"
								className="px-0"
								onClick={() => void sendCode({ email })}
								disabled={sending || resetting || resendSeconds > 0}
							>
								{sending && <Loader2 className="animate-spin" />}
								{resendSeconds
									? t("sys.login.passwordReset.resendCountdown", { seconds: resendSeconds })
									: t("sys.login.passwordReset.resendCode")}
							</Button>
						</div>
						<FormField
							control={passwordForm.control}
							name="verificationCode"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("sys.login.passwordReset.code")}</FormLabel>
									<FormControl>
										<Input
											autoComplete="one-time-code"
											inputMode="numeric"
											maxLength={6}
											readOnly={sending || resetting}
											{...field}
										/>
									</FormControl>
									<ResetFieldError>{t("sys.login.passwordReset.codeInvalid")}</ResetFieldError>
								</FormItem>
							)}
						/>
						<FormField
							control={passwordForm.control}
							name="password"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("sys.login.passwordReset.newPassword")}</FormLabel>
									<FormControl>
										<Input type="password" autoComplete="new-password" readOnly={sending || resetting} {...field} />
									</FormControl>
									<PasswordRequirements />
									<ResetFieldError>{t("sys.login.passwordPolicy.invalid")}</ResetFieldError>
								</FormItem>
							)}
						/>
						<FormField
							control={passwordForm.control}
							name="confirmPassword"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("sys.login.confirmPassword")}</FormLabel>
									<FormControl>
										<Input type="password" autoComplete="new-password" readOnly={sending || resetting} {...field} />
									</FormControl>
									<ResetFieldError>{t("sys.login.diffPwd")}</ResetFieldError>
								</FormItem>
							)}
						/>
						{requestErrorMessage}
						<Button type="submit" className="w-full" disabled={sending || resetting}>
							{resetting && <Loader2 className="animate-spin" />}
							{t("sys.login.forgetFormTitle")}
						</Button>
					</form>
				</Form>
			)}
			<div className="mt-4">
				<ReturnButton onClick={backToLogin} disabled={sending || resetting} />
			</div>
		</>
	);
}

export default function ResetForm() {
	const { loginState, backToLogin } = useLoginStateContext();

	return loginState === LoginStateEnum.RESET_PASSWORD ? <ResetPasswordFlow backToLogin={backToLogin} /> : null;
}
