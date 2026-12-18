import { useTranslation } from "react-i18next";
import { PASSWORD_MAX_LENGTH, PASSWORD_MIN_LENGTH } from "#/contracts/account";
import { FormDescription } from "@/ui/form";

export function PasswordRequirements() {
	const { t } = useTranslation();

	return (
		<FormDescription>
			{t("sys.login.passwordPolicy.requirements", { min: PASSWORD_MIN_LENGTH, max: PASSWORD_MAX_LENGTH })}
		</FormDescription>
	);
}
