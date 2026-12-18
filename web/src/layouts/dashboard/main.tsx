import { AuthGuard } from "@/components/auth/auth-guard";
import { LineLoading } from "@/components/loading";
import { useSettings } from "@/store/settingStore";
import { cn } from "@/utils";
import { flattenTrees } from "@/utils/tree";
import { concat } from "ramda";
import { Suspense, useMemo } from "react";
import { Outlet, ScrollRestoration, useLocation } from "react-router";
import { useFilteredNavData } from "./nav/nav-data";
import Page403 from "@/pages/sys/error/Page403";

const Main = () => {
  const { themeStretch } = useSettings();
  const navData = useFilteredNavData();

  const allItems = useMemo(
    () =>
      navData.reduce(
        (acc: any[], group) => concat(acc, flattenTrees(group.items)),
        [],
      ),
    [navData],
  );

  const { pathname } = useLocation();
  const currentNavAuth =
    allItems.find((item) => item.path === pathname)?.auth || [];

  return (
    <AuthGuard checkAny={currentNavAuth} fallback={<Page403 />}>
      <main
        data-slot="slash-layout-main"
        className={cn(
          "flex-auto w-full flex flex-col",
          "transition-[max-width] duration-300 ease-in-out",
          "px-4 sm:px-6 py-4 sm:py-6 md:px-8 mx-auto",
          {
            "max-w-full": themeStretch,
            "xl:max-w-screen-xl": !themeStretch,
          },
        )}
        style={{
          willChange: "max-width",
        }}
      >
        <Suspense fallback={<LineLoading />}>
          <Outlet />
          <ScrollRestoration />
        </Suspense>
      </main>
    </AuthGuard>
  );
};

export default Main;
