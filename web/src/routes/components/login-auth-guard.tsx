import { Navigate } from "react-router";
import useUserStore from "@/store/userStore";

type Props = {
	children: React.ReactNode;
};
export default function LoginAuthGuard({ children }: Props) {
	const isAuthenticated = useUserStore((state) => state.isAuthenticated);
	if (!isAuthenticated) {
		return <Navigate to="/auth/login" replace />;
	}

	return <>{children}</>;
}
