import { Icon } from "@/components/icon";
import { Button } from "@/ui/button";
import { useTranslation } from "react-i18next";

interface ReturnButtonProps {
	onClick?: () => void;
	disabled?: boolean;
}
export function ReturnButton({ onClick, disabled }: ReturnButtonProps) {
	const { t } = useTranslation();
	return (
		<Button
			type="button"
			variant="link"
			onClick={onClick}
			disabled={disabled}
			className="w-full cursor-pointer text-accent-foreground"
		>
			<Icon icon="solar:alt-arrow-left-linear" size={20} />
			<span className="text-sm">{t("sys.login.backSignIn")}</span>
		</Button>
	);
}
