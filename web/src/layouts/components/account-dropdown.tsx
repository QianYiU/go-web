import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";
import userService from "@/api/services/userService";
import { clearClientSession } from "@/auth/session";
import { useLoginStateContext } from "@/pages/sys/login/providers/login-provider";
import { useRouter } from "@/routes/hooks";
import { useFilteredNavData } from "@/layouts/dashboard/nav/nav-data";
import { flattenTrees } from "@/utils/tree";
import { useUserInfo } from "@/store/userStore";
import { Button } from "@/ui/button";
import { PrivateAvatar } from "@/components/upload/private-avatar";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/ui/dropdown-menu";

/**
 * Account Dropdown
 */
export default function AccountDropdown() {
	const { replace } = useRouter();
	const { username, nickname, email, avatar } = useUserInfo();
	const { backToLogin } = useLoginStateContext();
	const { t } = useTranslation();
	const pages = useFilteredNavData().flatMap(({ items }) => flattenTrees(items));
	const canOpen = (path: string) => pages.some((item) => item.path === path && !item.disabled && !item.hidden);
	const logout = async () => {
		try {
			await userService.logout();
		} catch (error) {
			console.log(error);
		} finally {
			clearClientSession(true);
			backToLogin();
			replace("/auth/login");
		}
	};

	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<Button variant="ghost" size="icon" className="rounded-full" aria-label={t("sys.login.accountMenu")}>
					<PrivateAvatar className="h-6 w-6 rounded-full" source={avatar} name={username} />
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent className="w-56">
				<div className="flex items-center gap-2 p-2">
					<PrivateAvatar className="h-10 w-10 rounded-full" source={avatar} name={username} />
					<div className="flex flex-col items-start">
						<div className="text-text-primary text-sm font-medium">{nickname || username}</div>
						<div className="text-text-secondary text-xs">{email}</div>
					</div>
				</div>
				<DropdownMenuSeparator />
				<DropdownMenuItem asChild>
					<NavLink to="https://docs-admin.slashspaces.com/" target="_blank">
						{t("sys.docs")}
					</NavLink>
				</DropdownMenuItem>
				{canOpen("/management/user/profile") && (
					<DropdownMenuItem asChild>
						<NavLink to="/management/user/profile">{t("sys.nav.user.profile")}</NavLink>
					</DropdownMenuItem>
				)}
				{canOpen("/management/user/account") && (
					<DropdownMenuItem asChild>
						<NavLink to="/management/user/account">{t("sys.nav.user.account")}</NavLink>
					</DropdownMenuItem>
				)}
				<DropdownMenuSeparator />
				<DropdownMenuItem className="font-bold text-warning" onClick={() => void logout()}>
					{t("sys.login.logout")}
				</DropdownMenuItem>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}
